package revolutbusiness

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/internal/crypto"
)

// demoKey is the test-only Ed25519 key Revolut's "Make a request" guide
// signs its example with; demoSignature is the signature the guide gives
// for "1783616701644GET/api/1.0/team-members".
const (
	demoKey       = "-----BEGIN PRIVATE KEY-----\nMC4CAQAwBQYDK2VwBCIEIJlVQCVDhqI3k4Z4DXDydAu7Mtzgu+EWRClctYhXn/MK\n-----END PRIVATE KEY-----\n"
	demoSignature = "XVZerlAdz6IyfC5jidsDqJf4AO8g1dx5BwFMUwO4DmoJqXrj/Q5VPOk3pf4cJl9B9cGgBNAzao9bsv/O2ADuDg=="
	demoTimestamp = int64(1783616701644)
)

func demoSigner(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	k, err := crypto.ParseSigningKey(demoKey)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// signedRequest is what a signing server received.
type signedRequest struct {
	method, path, query, timestamp, signature, body string
}

func signingServer(t *testing.T, answer string) (*Client, *[]signedRequest) {
	t.Helper()
	var got []signedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, signedRequest{r.Method, r.URL.EscapedPath(), r.URL.RawQuery,
			r.Header.Get("Revolut-Api-Timestamp"), r.Header.Get("Revolut-Api-Signature"), string(body)})
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	c := &Client{BaseURL: srv.URL + apiPath, Key: key, HTTP: srv.Client(), SigningKey: demoSigner(t),
		Now: func() time.Time { return time.UnixMilli(demoTimestamp) }}
	return c, &got
}

func TestSignedMessage(t *testing.T) {
	for _, tc := range []struct {
		method, path, query, body, want string
	}{
		{"get", "/api/1.0/team-members", "", "", "1783616701644GET/api/1.0/team-members"},
		{"GET", "/api/1.0/transactions", "account=acc-1&count=1000&from=2026-08-19T00%3A00%3A00Z", "",
			"1783616701644GET/api/1.0/transactionsaccount=acc-1&count=1000&from=2026-08-19T00%3A00%3A00Z"},
		{"POST", "/api/1.0/payment-drafts", "", `{"title":"x"}`, `1783616701644POST/api/1.0/payment-drafts{"title":"x"}`},
	} {
		if got := signedMessage("1783616701644", tc.method, tc.path, tc.query, []byte(tc.body)); got != tc.want {
			t.Errorf("signedMessage() = %q, want %q", got, tc.want)
		}
	}
}

func TestSignedGetMatchesRevolutsExample(t *testing.T) {
	c, got := signingServer(t, `[]`)
	var out []any

	if err := c.do(context.Background(), http.MethodGet, "/team-members", nil, &out); err != nil {
		t.Fatal(err)
	}

	r := (*got)[0]
	if r.timestamp != "1783616701644" || r.signature != demoSignature {
		t.Errorf("headers = %q %q, want the guide's timestamp and signature", r.timestamp, r.signature)
	}
}

func TestSignedRequestsCoverTheQueryAndTheBody(t *testing.T) {
	c, got := signingServer(t, `[]`)
	pub := c.SigningKey.Public().(ed25519.PublicKey)
	ctx := context.Background()

	if _, err := c.Transactions(ctx, "acc 1", time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var created any
	body := map[string]any{"title": "Pay <suppliers> & more", "payments": []map[string]any{{"amount": 12.5, "currency": "EUR"}}}
	if err := c.do(ctx, http.MethodPost, "/payment-drafts", body, &created); err != nil {
		t.Fatal(err)
	}

	tx, post := (*got)[0], (*got)[1]
	if tx.query == "" || !strings.Contains(tx.query, "account=acc+1") {
		t.Fatalf("query = %q", tx.query)
	}
	if want := `{"payments":[{"amount":12.5,"currency":"EUR"}],"title":"Pay <suppliers> & more"}`; post.body != want {
		t.Errorf("body = %s, want minified JSON as signed, %s", post.body, want)
	}
	for _, r := range []signedRequest{tx, post} {
		sig, err := base64.StdEncoding.DecodeString(r.signature)
		if err != nil || len(sig) != ed25519.SignatureSize {
			t.Fatalf("%s %s: signature %q is not 64 raw bytes in Base64", r.method, r.path, r.signature)
		}
		msg := r.timestamp + r.method + r.path + r.query + r.body
		if !ed25519.Verify(pub, []byte(msg), sig) {
			t.Errorf("%s %s: the signature does not cover %q", r.method, r.path, msg)
		}
	}
}

func TestUnsignedWithoutASigningKey(t *testing.T) {
	c, got := signingServer(t, `[]`)
	c.SigningKey = nil

	if _, err := c.Accounts(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := (*got)[0]; r.timestamp != "" || r.signature != "" {
		t.Errorf("headers = %q %q, want none", r.timestamp, r.signature)
	}
}

func TestErrorsSayWhyRevolutRefused(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{401, `{"code":9001,"message":"Invalid token"}`, ErrKeyRejected},
		{401, ``, ErrKeyRejected},
		{403, `{"error_id":"e","code":9002,"message":"This action is forbidden"}`, ErrPermission},
		{403, `{"code":9002,"message":"The following scopes are required: [transactions:read]"}`, ErrPermission},
		{401, `{"code":9002,"message":"Signature verification failure"}`, ErrSignature},
		{403, `{"code":"unauthenticated","message":"Missing request signature"}`, ErrSignature},
		{400, `{"message":"Timestamp rejected"}`, ErrTimestamp},
		{403, `{"code":9002,"message":"IP rejected"}`, ErrIPRejected},
		{401, `{"message":"Request from an IP address not on the allowlist"}`, ErrIPRejected},
		{429, `{"code":3162,"message":"Request rate limit has been reached"}`, ErrRateLimited},
		{400, `{"code":3000,"message":"Invalid IBAN"}`, ErrRefused},
		{422, `{"code":3000,"message":"Counterparty cannot be added"}`, ErrRefused},
	} {
		err := classify(tc.status, []byte(tc.body))
		if !errors.Is(err, tc.want) {
			t.Errorf("classify(%d, %s) = %v, want %v", tc.status, tc.body, err, tc.want)
		}
	}
	if err := classify(500, []byte(`{"message":"Oops"}`)); err == nil || errors.Is(err, ErrKeyRejected) || errors.Is(err, ErrPermission) {
		t.Errorf("server error = %v", err)
	}
}

func TestLinkSaysWhichFeedErrorItIs(t *testing.T) {
	for in, want := range map[error]error{
		ErrKeyRejected: bankfeed.ErrKeyRejected, ErrPermission: bankfeed.ErrPermission, ErrSignature: bankfeed.ErrSignature,
		ErrIPRejected: bankfeed.ErrIPNotAllowed, ErrTimestamp: bankfeed.ErrClock, ErrRateLimited: bankfeed.ErrRateLimited,
		errors.New("boom"): bankfeed.ErrFailed,
	} {
		if got := feedError(fmt.Errorf("%w: detail", in)); !errors.Is(got, want) {
			t.Errorf("feedError(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestLinkSignsWithTheConnectionsKey(t *testing.T) {
	c, got := signingServer(t, `[]`)
	l := Link{BaseURL: c.BaseURL, HTTP: c.HTTP}

	if _, err := l.Accounts(context.Background(), bankfeed.KeyAccess{Key: key, SigningKey: demoKey}); err != nil {
		t.Fatal(err)
	}
	if r := (*got)[0]; r.signature == "" || r.timestamp == "" {
		t.Errorf("unsigned: %+v", r)
	}
}
