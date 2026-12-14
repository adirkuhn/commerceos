package revolutbusiness

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adirkuhn/commerceos/domain/bankfeed"
)

const key = "test-api-key"

func fake(t *testing.T, routes map[string]http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":9002,"message":"Unauthorized"}`))
			return
		}
		h, ok := routes[r.Method+" "+strings.TrimPrefix(r.URL.Path, apiPath)]
		if !ok {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL + apiPath, Key: key, HTTP: srv.Client()}
}

// apiPath is where the Business API lives on its host; requests are signed
// from it on.
const apiPath = "/api/1.0"

func TestAccountsWithTheirIBAN(t *testing.T) {
	c := fake(t, map[string]http.HandlerFunc{
		"GET /accounts": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`[{"id":"acc-eur","name":" Main ","balance":100.5,"currency":"EUR","state":"active"},
				{"id":"acc-usd","name":"USD","balance":0,"currency":"USD","state":"active"},
				{"id":"acc-old","name":"Old","balance":0,"currency":"EUR","state":"inactive"}]`))
		},
		"GET /accounts/acc-eur/bank-details": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`[{"account_no":"12345678","sort_code":"040004","schemes":["faster_payments"]},
				{"iban":"NL91 ABNA 0417 1643 00","bic":"EXBKNL2A","schemes":["sepa"]}]`))
		},
		"GET /accounts/acc-usd/bank-details": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`[{"iban":"GB82WEST12345698765432","bic":"EXBKGB2L","schemes":["swift"]}]`))
		},
	})
	got, err := c.Accounts(context.Background())
	if err != nil || len(got) != 2 {
		t.Fatalf("Accounts() = %+v, %v; want the two active ones", got, err)
	}
	if got[0].ID != "acc-eur" || got[0].IBAN != "NL91ABNA0417164300" || got[0].Currency != "EUR" || got[0].Name != "Main" {
		t.Errorf("EUR account = %+v, want its SEPA IBAN", got[0])
	}
	if got[1].IBAN != "GB82WEST12345698765432" || got[1].Currency != "USD" {
		t.Errorf("USD account = %+v", got[1])
	}
}

func TestTransactionsPageBackAndReadTheAccountsLeg(t *testing.T) {
	from := time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC)
	calls := 0
	c := fake(t, map[string]http.HandlerFunc{
		"GET /transactions": func(w http.ResponseWriter, r *http.Request) {
			calls++
			q := r.URL.Query()
			if q.Get("account") != "acc-eur" || q.Get("from") != "2026-08-19T00:00:00Z" || q.Get("count") != "2" {
				t.Errorf("query = %v", q)
			}
			switch q.Get("to") {
			case "":
				_, _ = w.Write([]byte(`[
					{"id":"tx-3","type":"card_payment","state":"completed","created_at":"2026-11-02T10:00:00Z","completed_at":"2026-11-03T10:00:00Z",
					 "merchant":{"name":"Example Cloud","city":"Example City"},"legs":[{"leg_id":"l3","account_id":"acc-eur","amount":-22.27,"fee":0,"currency":"EUR","bill_amount":25.0,"bill_currency":"USD","description":"Example Cloud"}]},
					{"id":"tx-2","type":"transfer","state":"completed","created_at":"2026-11-01T10:00:00Z","completed_at":"2026-11-02T10:00:00Z",
					 "reference":"INV-2026-77","legs":[{"leg_id":"l2","account_id":"acc-eur","amount":-25.5,"fee":0.2,"currency":"EUR","description":"To Hosting Company"}]}]`))
			case "2026-11-01T10:00:00Z":
				_, _ = w.Write([]byte(`[
					{"id":"tx-1","type":"transfer","state":"completed","created_at":"2026-10-31T10:00:00Z","completed_at":"2026-11-01T10:00:00Z",
					 "reference":"Invoice 2026-0001","legs":[{"leg_id":"l1","account_id":"acc-eur","amount":250,"currency":"EUR","description":"Payment from Example Client B.V."}]},
					{"id":"tx-0","type":"exchange","state":"completed","created_at":"2026-10-30T10:00:00Z","completed_at":"2026-10-30T10:00:00Z",
					 "legs":[{"leg_id":"a","account_id":"acc-usd","amount":-10,"currency":"USD","description":"Exchanged to EUR"},{"leg_id":"b","account_id":"acc-eur","amount":9.1,"currency":"EUR","description":"Exchanged from USD"}]}]`))
			case "2026-10-30T10:00:00Z":
				_, _ = w.Write([]byte(`[{"id":"tx-p","type":"card_payment","state":"pending","created_at":"2026-10-29T10:00:00Z","legs":[{"leg_id":"p","account_id":"acc-eur","amount":-1,"currency":"EUR","description":"Pending"}]}]`))
			default:
				t.Errorf("to = %q", q.Get("to"))
				_, _ = w.Write([]byte(`[]`))
			}
		},
	})
	c.PageSize = 2
	got, err := c.Transactions(context.Background(), "acc-eur", from)
	if err != nil || calls != 3 || len(got) != 4 {
		t.Fatalf("Transactions() = %+v, %v after %d calls; want the four completed ones", got, err, calls)
	}
	// Oldest first.
	exchange, in, out, card := got[0], got[1], got[2], got[3]
	if exchange.AmountMinor != 910 || exchange.Description != "Exchanged from USD" || exchange.ExternalID != "tx-0" {
		t.Errorf("exchange = %+v, want this account's leg", exchange)
	}
	if in.AmountMinor != 25000 || in.CounterpartyName != "Example Client B.V." || in.Description != "Invoice 2026-0001" ||
		!in.BookingDate.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) || in.ValueDate == nil || !in.ValueDate.Equal(time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)) || in.Code != "TRANSFER" {
		t.Errorf("incoming = %+v", in)
	}
	if out.AmountMinor != -2570 || out.CounterpartyName != "Hosting Company" || out.Description != "INV-2026-77" {
		t.Errorf("outgoing = %+v, want the fee in the amount", out)
	}
	if card.AmountMinor != -2227 || card.CounterpartyName != "Example Cloud" || card.Description != "Example Cloud USD 25.00" || card.Currency != "EUR" {
		t.Errorf("card = %+v", card)
	}
}

func TestTransactionsRefusesUnreadableOnes(t *testing.T) {
	for name, body := range map[string]string{
		"no date":    `[{"id":"x","state":"completed","legs":[{"account_id":"acc","amount":1,"currency":"EUR"}]}]`,
		"bad amount": `[{"id":"x","state":"completed","completed_at":"2026-11-01T10:00:00Z","legs":[{"account_id":"acc","amount":1.005,"currency":"EUR"}]}]`,
	} {
		c := fake(t, map[string]http.HandlerFunc{
			"GET /transactions": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) },
		})
		if _, err := c.Transactions(context.Background(), "acc", time.Now()); err == nil {
			t.Errorf("%s: Transactions() succeeded", name)
		}
	}
}

func TestErrors(t *testing.T) {
	c := fake(t, map[string]http.HandlerFunc{
		"GET /transactions": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"Too many requests"}`))
		},
		"GET /accounts": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"Oops"}`))
		},
	})
	ctx := context.Background()
	if _, err := c.Transactions(ctx, "acc", time.Now()); !errors.Is(err, ErrRateLimited) {
		t.Errorf("rate limited = %v", err)
	}
	if _, err := c.Accounts(ctx); err == nil || errors.Is(err, ErrKeyRejected) {
		t.Errorf("server error = %v", err)
	}
	c.Key = "wrong"
	if _, err := c.Accounts(ctx); !errors.Is(err, ErrKeyRejected) {
		t.Errorf("wrong key = %v", err)
	}
}

func TestLinkSpeaksTheFeedErrors(t *testing.T) {
	c := fake(t, map[string]http.HandlerFunc{
		"GET /accounts": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`[{"id":"acc","name":"Main","currency":"EUR","state":"active"}]`))
		},
		"GET /accounts/acc/bank-details": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) },
		"GET /transactions": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"Slow down"}`))
		},
	})
	ctx := context.Background()
	l := Link{BaseURL: c.BaseURL, HTTP: c.HTTP}
	var _ bankfeed.KeyLink = l

	accounts, err := l.Accounts(ctx, bankfeed.KeyAccess{Key: key})
	if err != nil || len(accounts) != 1 || accounts[0].ExternalID != "acc" || accounts[0].Name != "Main" || accounts[0].IBAN != "" {
		t.Errorf("Accounts() = %+v, %v", accounts, err)
	}
	if _, err := l.Accounts(ctx, bankfeed.KeyAccess{Key: "revoked"}); !errors.Is(err, bankfeed.ErrKeyRejected) || errors.Is(err, bankfeed.ErrExpired) {
		t.Errorf("revoked key = %v, want ErrKeyRejected and not ErrExpired", err)
	}
	if _, err := l.Feed(bankfeed.KeyAccess{Key: key}).Transactions(ctx, "acc", time.Now()); !errors.Is(err, bankfeed.ErrRateLimited) {
		t.Errorf("rate limited = %v", err)
	}
	if _, err := l.Accounts(ctx, bankfeed.KeyAccess{Key: " "}); !errors.Is(err, bankfeed.ErrNotConfigured) {
		t.Errorf("no key = %v, want ErrNotConfigured", err)
	}
	if _, err := l.Accounts(ctx, bankfeed.KeyAccess{Key: key, SigningKey: "not a key"}); !errors.Is(err, bankfeed.ErrNotConfigured) {
		t.Errorf("unreadable signing key = %v, want ErrNotConfigured", err)
	}
}

func TestCounterparty(t *testing.T) {
	for in, want := range map[string]string{
		"To Hosting Company": "Hosting Company", "Payment from Example B.V.": "Example B.V.", "Money added from Jan Voorbeeld": "Jan Voorbeeld",
		"Transfer to Beispiel GmbH": "Beispiel GmbH", "Exchanged to EUR": "",
	} {
		if got := counterparty(in); got != want {
			t.Errorf("counterparty(%q) = %q, want %q", in, got, want)
		}
	}
}
