package enablebanking

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const appID = "00000000-0000-4000-8000-000000000001"

var now = time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)

// testKey is generated once: RSA key generation is slow.
var testKey = func() *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return key
}()

// fakeAPI checks every request's token and answers from routes.
func fakeAPI(t *testing.T, routes map[string]http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkToken(t, r, &testKey.PublicKey)
		h, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, ApplicationID: appID, Key: testKey, HTTP: srv.Client(), Now: func() time.Time { return now }}
}

func checkToken(t *testing.T, r *http.Request, pub *rsa.PublicKey) {
	t.Helper()
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	parts := strings.Split(token, ".")
	if !ok || len(parts) != 3 {
		t.Fatalf("authorization = %q", r.Header.Get("Authorization"))
	}
	var header, claims map[string]any
	for i, v := range []*map[string]any{&header, &claims} {
		raw, err := base64.RawURLEncoding.DecodeString(parts[i])
		if err != nil || json.Unmarshal(raw, v) != nil {
			t.Fatalf("token part %d = %q", i, parts[i])
		}
	}
	if header["alg"] != "RS256" || header["typ"] != "JWT" || header["kid"] != appID {
		t.Errorf("header = %v", header)
	}
	if claims["iss"] != "enablebanking.com" || claims["aud"] != "api.enablebanking.com" || claims["iat"] != float64(now.Unix()) || claims["exp"] != float64(now.Add(time.Hour).Unix()) {
		t.Errorf("claims = %v", claims)
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
		t.Errorf("signature: %v", err)
	}
}

func TestBanks(t *testing.T) {
	c := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /aspsps": func(w http.ResponseWriter, r *http.Request) {
			if q := r.URL.Query(); q.Get("country") != "NL" || q.Get("psu_type") != "business" || q.Get("service") != "AIS" {
				t.Errorf("query = %v", q)
			}
			_, _ = w.Write([]byte(`{"aspsps":[{"name":"Example Bank","country":"NL","logo":"https://example.com/logo.png","psu_types":["business","personal"],"maximum_consent_validity":15552000,"bic":"EXBKNL2A"}]}`))
		},
	})
	got, err := c.Banks(context.Background(), "NL")
	if err != nil || len(got) != 1 {
		t.Fatalf("Banks() = %+v, %v", got, err)
	}
	if b := got[0]; b.Name != "Example Bank" || b.Country != "NL" || b.Logo != "https://example.com/logo.png" || b.MaxConsent != 180*24*time.Hour {
		t.Errorf("bank = %+v", b)
	}
}

func TestAuthorizeSessionAndClose(t *testing.T) {
	c := fakeAPI(t, map[string]http.HandlerFunc{
		"POST /auth": func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			access, _ := body["access"].(map[string]any)
			aspsp, _ := body["aspsp"].(map[string]any)
			if access["valid_until"] != "2027-05-16T09:00:00Z" || aspsp["name"] != "Example Bank" || aspsp["country"] != "NL" || body["state"] != "s1" ||
				body["redirect_url"] != "https://shop.example.com/bank/callback" || body["psu_type"] != "business" {
				t.Errorf("auth body = %v", body)
			}
			_, _ = w.Write([]byte(`{"url":"https://bank.example.com/login?x=1","authorization_id":"a1"}`))
		},
		"POST /sessions": func(w http.ResponseWriter, r *http.Request) {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["code"] != "c1" {
				t.Errorf("session body = %v", body)
			}
			_, _ = w.Write([]byte(`{"session_id":"s-1","access":{"valid_until":"2027-05-16T09:00:00.000000+00:00"},"aspsp":{"name":"Example Bank","country":"NL"},
				"accounts":[{"uid":"u-1","account_id":{"iban":"NL91 ABNA 0417 1643 00"},"name":"Business","currency":"EUR"},{"uid":"u-2","account_id":{"iban":null},"currency":"EUR"}]}`))
		},
		"DELETE /sessions/s-1": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"message":"OK"}`)) },
	})
	ctx := context.Background()
	url, err := c.Authorize(ctx, Authorization{Bank: "Example Bank", Country: "NL", State: "s1", RedirectURL: "https://shop.example.com/bank/callback", ValidUntil: now.Add(180 * 24 * time.Hour)})
	if err != nil || url != "https://bank.example.com/login?x=1" {
		t.Fatalf("Authorize() = %q, %v", url, err)
	}
	s, err := c.Session(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "s-1" || !s.ValidUntil.Equal(now.Add(180*24*time.Hour)) || len(s.Accounts) != 2 {
		t.Fatalf("Session() = %+v", s)
	}
	if a := s.Accounts[0]; a.UID != "u-1" || a.IBAN != "NL91ABNA0417164300" || a.Currency != "EUR" || a.Name != "Business" {
		t.Errorf("first account = %+v", a)
	}
	if s.Accounts[1].IBAN != "" {
		t.Errorf("account without IBAN = %+v", s.Accounts[1])
	}
	if err := c.Close(ctx, "s-1"); err != nil {
		t.Errorf("Close() = %v", err)
	}
}

func TestAuthorizeWithoutAnAddressFails(t *testing.T) {
	c := fakeAPI(t, map[string]http.HandlerFunc{
		"POST /auth": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) },
	})
	if _, err := c.Authorize(context.Background(), Authorization{ValidUntil: now}); err == nil {
		t.Error("Authorize() without an address succeeded")
	}
}

func TestTransactionsFollowsPagesAndReadsBooked(t *testing.T) {
	calls := 0
	c := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /accounts/u-1/transactions": func(w http.ResponseWriter, r *http.Request) {
			calls++
			q := r.URL.Query()
			if q.Get("date_from") != "2026-11-01" || q.Get("transaction_status") != "BOOK" {
				t.Errorf("query = %v", q)
			}
			if q.Get("continuation_key") == "" {
				_, _ = w.Write([]byte(`{"transactions":[{"entry_reference":"E1","transaction_amount":{"amount":"250.00","currency":"EUR"},"credit_debit_indicator":"CRDT","status":"BOOK","booking_date":"2026-11-02","value_date":"2026-11-01",
					"debtor":{"name":"Example Client B.V."},"debtor_account":{"iban":"NL02ABNA0123456789"},"remittance_information":["Invoice 2026-0001","thanks"],"bank_transaction_code":{"code":"RCDT","sub_code":"ESCT"}}],"continuation_key":"k2"}`))
				return
			}
			if q.Get("continuation_key") != "k2" {
				t.Errorf("continuation_key = %q", q.Get("continuation_key"))
			}
			_, _ = w.Write([]byte(`{"transactions":[{"entry_reference":"E2","transaction_amount":{"amount":"25.50","currency":"EUR"},"credit_debit_indicator":"DBIT","status":"BOOK","booking_date":"2026-11-03",
				"creditor":{"name":"Hosting Company"},"creditor_account":{"iban":"NL44 RABO 0123 4567 89"},"remittance_information":["Monthly hosting plan"]},
				{"transaction_amount":{"amount":"1.00","currency":"EUR"},"credit_debit_indicator":"DBIT","status":"PDNG","value_date":"2026-11-04"}],"continuation_key":null}`))
		},
	})
	got, err := c.Transactions(context.Background(), "u-1", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || calls != 2 || len(got) != 2 {
		t.Fatalf("Transactions() = %+v, %v after %d calls", got, err, calls)
	}
	in, out := got[0], got[1]
	if in.AmountMinor != 25000 || !in.BookingDate.Equal(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)) || in.ValueDate == nil || !in.ValueDate.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) ||
		in.CounterpartyName != "Example Client B.V." || in.CounterpartyIBAN != "NL02ABNA0123456789" ||
		in.Description != "Invoice 2026-0001 thanks" || in.ExternalID != "E1" || in.Code != "RCDT ESCT" || in.Currency != "EUR" {
		t.Errorf("incoming = %+v", in)
	}
	if out.AmountMinor != -2550 || out.CounterpartyName != "Hosting Company" || out.CounterpartyIBAN != "NL44RABO0123456789" || out.Description != "Monthly hosting plan" || out.ValueDate != nil {
		t.Errorf("outgoing = %+v", out)
	}
}

func TestTransactionsFallsBackToOtherDates(t *testing.T) {
	c := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /accounts/u-1/transactions": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"transactions":[
				{"entry_reference":"V","transaction_amount":{"amount":"1.00","currency":"EUR"},"credit_debit_indicator":"CRDT","value_date":"2026-11-05"},
				{"entry_reference":"T","transaction_amount":{"amount":"1.00","currency":"EUR"},"credit_debit_indicator":"CRDT","transaction_date":"2026-11-06"}]}`))
		},
	})
	got, err := c.Transactions(context.Background(), "u-1", now)
	if err != nil || len(got) != 2 {
		t.Fatalf("Transactions() = %+v, %v", got, err)
	}
	if got[0].BookingDate.Day() != 5 || got[1].BookingDate.Day() != 6 {
		t.Errorf("dates = %v, %v", got[0].BookingDate, got[1].BookingDate)
	}
}

func TestTransactionsRefusesUnreadableOnes(t *testing.T) {
	for name, body := range map[string]string{
		"no date":    `{"transactions":[{"entry_reference":"X","transaction_amount":{"amount":"1.00","currency":"EUR"},"credit_debit_indicator":"CRDT"}]}`,
		"bad amount": `{"transactions":[{"entry_reference":"X","transaction_amount":{"amount":"1.005","currency":"EUR"},"credit_debit_indicator":"CRDT","booking_date":"2026-11-01"}]}`,
	} {
		c := fakeAPI(t, map[string]http.HandlerFunc{
			"GET /accounts/u-1/transactions": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) },
		})
		if _, err := c.Transactions(context.Background(), "u-1", now); err == nil {
			t.Errorf("%s: Transactions() succeeded", name)
		}
	}
}

func TestErrors(t *testing.T) {
	c := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /accounts/gone/transactions": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401,"message":"Session expired","error":"EXPIRED_SESSION"}`))
		},
		"GET /accounts/busy/transactions": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"code":429,"message":"Too many","error":"ASPSP_RATE_LIMIT_EXCEEDED"}`))
		},
		"GET /accounts/broken/transactions": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"code":502,"message":"Bank unavailable","error":"ASPSP_ERROR"}`))
		},
		"GET /accounts/badkey/transactions": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401,"message":"Invalid token","error":"UNAUTHORIZED_ACCESS"}`))
		},
	})
	ctx := context.Background()
	if _, err := c.Transactions(ctx, "gone", now); !errors.Is(err, ErrExpired) {
		t.Errorf("expired = %v", err)
	}
	if _, err := c.Transactions(ctx, "busy", now); !errors.Is(err, ErrRateLimited) {
		t.Errorf("rate limited = %v", err)
	}
	if _, err := c.Transactions(ctx, "broken", now); err == nil || errors.Is(err, ErrExpired) || !strings.Contains(err.Error(), "Bank unavailable") {
		t.Errorf("bank error = %v", err)
	}
	if _, err := c.Transactions(ctx, "badkey", now); err == nil || errors.Is(err, ErrExpired) {
		t.Errorf("bad key = %v, want a setup error, not an expired link", err)
	}
}

func TestBalancePrefersClosingBooked(t *testing.T) {
	c := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /accounts/u-1/balances": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"balances":[
				{"balance_amount":{"amount":"900.00","currency":"EUR"},"balance_type":"ITAV","reference_date":"2026-11-16"},
				{"balance_amount":{"amount":"-12.50","currency":"EUR"},"balance_type":"ITBD"},
				{"balance_amount":{"amount":"1234.56","currency":"EUR"},"balance_type":"CLBD","reference_date":"2026-11-16"}]}`))
		},
	})
	b, ok, err := c.Balance(context.Background(), "u-1")
	if err != nil || !ok {
		t.Fatalf("balance: %v %v", ok, err)
	}
	if b.AmountMinor != 123456 || b.Currency != "EUR" || b.On.Format(time.DateOnly) != "2026-11-16" {
		t.Fatalf("balance = %+v", b)
	}
}

func TestBalanceInterimBookedWithoutDateIsToday(t *testing.T) {
	c := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /accounts/u-1/balances": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"balances":[{"balance_amount":{"amount":"-12.50","currency":"EUR"},"balance_type":"ITBD"}]}`))
		},
	})
	b, ok, err := c.Balance(context.Background(), "u-1")
	if err != nil || !ok || b.AmountMinor != -1250 || !b.On.Equal(time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("balance = %+v %v %v", b, ok, err)
	}
}

func TestBalanceWithoutBookedKind(t *testing.T) {
	c := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /accounts/u-1/balances": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"balances":[{"balance_amount":{"amount":"5.00","currency":"EUR"},"balance_type":"CLAV"}]}`))
		},
	})
	b, ok, err := c.Balance(context.Background(), "u-1")
	if err != nil || ok {
		t.Fatalf("want none, got %v %v", ok, err)
	}
	if strings.Join(b.Types, ",") != "CLAV" {
		t.Fatalf("types = %v, want the types the bank gave (#328)", b.Types)
	}
}

// #328: banks that give only other booked balances. The previous day's
// closing balance counts as is; the opening balance of a day is the
// close of the day before.
func TestBalanceOtherBookedKinds(t *testing.T) {
	cases := map[string]struct {
		body, on string
	}{
		"previously closed booked": {`{"balance_amount":{"amount":"10.00","currency":"EUR"},"balance_type":"PRCD","reference_date":"2026-11-16"}`, "2026-11-16"},
		"opening booked":           {`{"balance_amount":{"amount":"10.00","currency":"EUR"},"balance_type":"OPBD","reference_date":"2026-11-17"}`, "2026-11-16"},
		"opening booked, no date":  {`{"balance_amount":{"amount":"10.00","currency":"EUR"},"balance_type":"OPBD"}`, "2026-11-16"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := fakeAPI(t, map[string]http.HandlerFunc{
				"GET /accounts/u-1/balances": func(w http.ResponseWriter, _ *http.Request) {
					_, _ = w.Write([]byte(`{"balances":[{"balance_amount":{"amount":"99.00","currency":"EUR"},"balance_type":"XPCD"},` + tc.body + `]}`))
				},
			})
			b, ok, err := c.Balance(context.Background(), "u-1")
			if err != nil || !ok || b.AmountMinor != 1000 || b.On.Format(time.DateOnly) != tc.on {
				t.Fatalf("balance = %+v %v %v, want 10.00 on %s", b, ok, err, tc.on)
			}
		})
	}
}

func TestBalanceClosingBookedBeatsTheOthers(t *testing.T) {
	c := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /accounts/u-1/balances": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"balances":[
				{"balance_amount":{"amount":"1.00","currency":"EUR"},"balance_type":"OPBD","reference_date":"2026-11-16"},
				{"balance_amount":{"amount":"2.00","currency":"EUR"},"balance_type":"CLBD","reference_date":"2026-11-16"}]}`))
		},
	})
	if b, ok, err := c.Balance(context.Background(), "u-1"); err != nil || !ok || b.AmountMinor != 200 {
		t.Fatalf("balance = %+v %v %v", b, ok, err)
	}
}
