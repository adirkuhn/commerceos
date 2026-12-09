package enablebanking

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"testing"

	"github.com/adirkuhn/commerceos/domain/bankfeed"
)

func pemPKCS1() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(testKey)}))
}

func fixed(cfg Config) func(context.Context) (Config, error) {
	return func(context.Context) (Config, error) { return cfg, nil }
}

func TestProviderFollowsTheConfig(t *testing.T) {
	c := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /aspsps": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"aspsps":[]}`)) },
	})
	ctx := context.Background()
	p := &Provider{HTTP: c.HTTP, BaseURL: c.BaseURL, Now: c.Now}

	p.Config = fixed(Config{ApplicationID: appID, PrivateKeyPEM: pemPKCS1()})
	if _, err := p.Link(ctx); !errors.Is(err, bankfeed.ErrOff) {
		t.Errorf("off: Link() = %v, want ErrOff", err)
	}
	if err := p.Check(ctx); err != nil {
		t.Errorf("Check() while off = %v, want it to try the application", err)
	}
	p.Config = fixed(Config{Enabled: true, ApplicationID: appID})
	if _, err := p.Link(ctx); !errors.Is(err, bankfeed.ErrNotConfigured) {
		t.Errorf("no key: Link() = %v", err)
	}
	p.Config = fixed(Config{Enabled: true, ApplicationID: appID, PrivateKeyPEM: "not a key"})
	if _, err := p.Link(ctx); !errors.Is(err, bankfeed.ErrNotConfigured) {
		t.Errorf("bad key: Link() = %v", err)
	}
	p.Config = fixed(Config{Enabled: true, ApplicationID: appID, PrivateKeyPEM: pemPKCS1()})
	l, err := p.Link(ctx)
	if err != nil {
		t.Fatalf("Link() = %v", err)
	}
	if _, err := l.Banks(ctx, "NL"); err != nil {
		t.Errorf("Banks() = %v", err)
	}
}

func TestProviderPassesConfigErrorsOn(t *testing.T) {
	boom := errors.New("settings unavailable")
	p := &Provider{Config: func(context.Context) (Config, error) { return Config{}, boom }}
	if _, err := p.Link(context.Background()); !errors.Is(err, boom) {
		t.Errorf("Link() = %v", err)
	}
	if err := p.Check(context.Background()); !errors.Is(err, boom) {
		t.Errorf("Check() = %v", err)
	}
}

func TestParseRSAKeyTakesPKCS1AndPKCS8(t *testing.T) {
	if _, err := ParseRSAKey(pemPKCS1()); err != nil {
		t.Errorf("PKCS#1: %v", err)
	}
	raw, err := x509.MarshalPKCS8PrivateKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseRSAKey(string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}))); err != nil {
		t.Errorf("PKCS#8: %v", err)
	}
	for _, bad := range []string{"", "nope", "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"} {
		if _, err := ParseRSAKey(bad); err == nil {
			t.Errorf("ParseRSAKey(%q) succeeded", bad)
		}
	}
}

func TestLinkSpeaksTheFeedErrors(t *testing.T) {
	c := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /accounts/gone/transactions": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Session expired","error":"EXPIRED_SESSION"}`))
		},
		"GET /accounts/busy/transactions": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"Slow down","error":"ASPSP_RATE_LIMIT_EXCEEDED"}`))
		},
		"GET /accounts/broken/transactions": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"Oops"}`))
		},
		"POST /sessions": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"session_id":"s-9","access":{"valid_until":"2027-01-01T00:00:00Z"},"accounts":[{"uid":"u-9","account_id":{"iban":"NL91ABNA0417164300"},"currency":"EUR","name":"Main"}]}`))
		},
	})
	ctx := context.Background()
	p := &Provider{HTTP: c.HTTP, BaseURL: c.BaseURL, Now: c.Now, Config: fixed(Config{Enabled: true, ApplicationID: appID, PrivateKeyPEM: pemPKCS1()})}
	l, err := p.Link(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Transactions(ctx, "gone", now); !errors.Is(err, bankfeed.ErrExpired) {
		t.Errorf("expired = %v", err)
	}
	if _, err := l.Transactions(ctx, "busy", now); !errors.Is(err, bankfeed.ErrRateLimited) {
		t.Errorf("rate limited = %v", err)
	}
	if _, err := l.Transactions(ctx, "broken", now); !errors.Is(err, bankfeed.ErrFailed) {
		t.Errorf("failed = %v", err)
	}
	s, err := l.Session(ctx, "c")
	if err != nil || s.ID != "s-9" || len(s.Accounts) != 1 || s.Accounts[0].ExternalID != "u-9" || s.Accounts[0].IBAN != "NL91ABNA0417164300" || s.Accounts[0].Name != "Main" {
		t.Errorf("Session() = %+v, %v", s, err)
	}
	var _ bankfeed.ConsentLink = l
}
