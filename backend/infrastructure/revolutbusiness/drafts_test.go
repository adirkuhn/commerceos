package revolutbusiness

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adirkuhn/commerceos/domain/bankfeed"
)

// draftServer answers like Revolut; routes are "METHOD /path?query".
func draftServer(t *testing.T, routes map[string]func(body []byte) (int, string)) (Link, *[]string) {
	t.Helper()
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, apiPath)
		if r.URL.RawQuery != "" {
			key += "?" + r.URL.RawQuery
		}
		calls = append(calls, key)
		h, ok := routes[key]
		if !ok {
			t.Errorf("unexpected %s", key)
			http.NotFound(w, r)
			return
		}
		status, answer := h(body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	return Link{BaseURL: srv.URL + apiPath, HTTP: srv.Client()}, &calls
}

func ok(answer string) func([]byte) (int, string) {
	return func([]byte) (int, string) { return http.StatusOK, answer }
}

var twoSuppliers = bankfeed.Draft{
	Title: "CommerceOS COabc", AccountID: "acc-eur", Date: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
	Payments: []bankfeed.DraftPayment{
		{Name: "Example Supplier B.V.", IBAN: "NL91ABNA0417164300", AmountMinor: 12550, Currency: "EUR", Reference: "INV-1"},
		{Name: "Beispiel GmbH", IBAN: "DE89370400440532013000", BIC: "COBADEFFXXX", AmountMinor: 9900, Currency: "EUR", Reference: "RF18539007547034"},
		{Name: "Example Supplier B.V.", IBAN: "NL91ABNA0417164300", AmountMinor: 100, Currency: "EUR", Reference: "INV-2"},
	},
}

func TestCreateDraftFindsOrMakesTheCounterparties(t *testing.T) {
	var made, draft map[string]any
	l, calls := draftServer(t, map[string]func([]byte) (int, string){
		"GET /payment-drafts": ok(`{"payment_orders":[{"id":"older","title":"Something else","payments_count":1}]}`),
		"GET /counterparties?iban=NL91ABNA0417164300": ok(`[
			{"id":"gone","state":"deleted","accounts":[{"id":"x","iban":"NL91ABNA0417164300","currency":"EUR"}]},
			{"id":"cp-1","state":"created","accounts":[{"id":"cpa-usd","iban":"NL91ABNA0417164300","currency":"USD"},{"id":"cpa-1","iban":"NL91ABNA0417164300","currency":"EUR"}]}]`),
		"GET /counterparties?iban=DE89370400440532013000": ok(`[]`),
		"POST /counterparty": func(body []byte) (int, string) {
			_ = json.Unmarshal(body, &made)
			return http.StatusOK, `{"id":"cp-2","state":"created","accounts":[{"id":"cpa-2","iban":"DE89370400440532013000","currency":"EUR"}]}`
		},
		"POST /payment-drafts": func(body []byte) (int, string) {
			_ = json.Unmarshal(body, &draft)
			return http.StatusCreated, `{"id":"draft-1"}`
		},
	})

	id, err := l.CreateDraft(context.Background(), bankfeed.KeyAccess{Key: key, SigningKey: demoKey}, twoSuppliers)

	if err != nil || id != "draft-1" {
		t.Fatalf("CreateDraft() = %q, %v", id, err)
	}
	if want := map[string]any{"company_name": "Beispiel GmbH", "bank_country": "DE", "currency": "EUR", "iban": "DE89370400440532013000", "bic": "COBADEFFXXX"}; !equalJSON(made, want) {
		t.Errorf("counterparty made = %v, want %v", made, want)
	}
	want := map[string]any{"title": "CommerceOS COabc", "schedule_for": "2026-12-15", "payments": []any{
		map[string]any{"account_id": "acc-eur", "receiver": map[string]any{"counterparty_id": "cp-1", "account_id": "cpa-1"}, "amount": 125.5, "currency": "EUR", "reference": "INV-1"},
		map[string]any{"account_id": "acc-eur", "receiver": map[string]any{"counterparty_id": "cp-2", "account_id": "cpa-2"}, "amount": 99.0, "currency": "EUR", "reference": "RF18539007547034"},
		map[string]any{"account_id": "acc-eur", "receiver": map[string]any{"counterparty_id": "cp-1", "account_id": "cpa-1"}, "amount": 1.0, "currency": "EUR", "reference": "INV-2"},
	}}
	if !equalJSON(draft, want) {
		t.Errorf("draft = %v\nwant %v", draft, want)
	}
	if n := strings.Count(strings.Join(*calls, "\n"), "GET /counterparties?iban=NL91"); n != 1 {
		t.Errorf("the same supplier was looked up %d times", n)
	}
}

func TestCreateDraftTakesTheDraftAlreadyThere(t *testing.T) {
	l, calls := draftServer(t, map[string]func([]byte) (int, string){
		"GET /payment-drafts": ok(`{"payment_orders":[{"id":"draft-1","title":"CommerceOS COabc","payments_count":3}]}`),
	})

	id, err := l.CreateDraft(context.Background(), bankfeed.KeyAccess{Key: key}, twoSuppliers)

	if err != nil || id != "draft-1" || len(*calls) != 1 {
		t.Errorf("CreateDraft() = %q, %v after %v; want the draft sent before, and nothing made", id, err, *calls)
	}
}

func TestCreateDraftSaysWhichPayeeWasRefused(t *testing.T) {
	l, _ := draftServer(t, map[string]func([]byte) (int, string){
		"GET /payment-drafts":                             ok(`{"payment_orders":[]}`),
		"GET /counterparties?iban=NL91ABNA0417164300":     ok(`[{"id":"cp-1","state":"created","accounts":[{"id":"cpa-1","iban":"NL91ABNA0417164300","currency":"EUR"}]}]`),
		"GET /counterparties?iban=DE89370400440532013000": ok(`[]`),
		"POST /counterparty": func([]byte) (int, string) {
			return http.StatusBadRequest, `{"code":3000,"message":"Invalid IBAN"}`
		},
	})

	_, err := l.CreateDraft(context.Background(), bankfeed.KeyAccess{Key: key}, twoSuppliers)

	var pe *bankfeed.PayeeError
	if !errors.As(err, &pe) || pe.Index != 1 || !errors.Is(err, bankfeed.ErrPayeeRefused) {
		t.Errorf("CreateDraft() = %v, want the second payee refused", err)
	}
}

func TestCreateDraftErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		routes map[string]func([]byte) (int, string)
		want   error
	}{
		"no permission": {map[string]func([]byte) (int, string){
			"GET /payment-drafts": func([]byte) (int, string) {
				return http.StatusForbidden, `{"code":9002,"message":"The following scopes are required: [payment-drafts:read]"}`
			}}, bankfeed.ErrPermission},
		"draft refused": {map[string]func([]byte) (int, string){
			"GET /payment-drafts":                         ok(`{"payment_orders":[]}`),
			"GET /counterparties?iban=NL91ABNA0417164300": ok(`[{"id":"cp-1","state":"created","accounts":[{"id":"cpa-1","iban":"NL91ABNA0417164300","currency":"EUR"}]}]`),
			"POST /payment-drafts":                        func([]byte) (int, string) { return http.StatusBadRequest, `{"code":3000,"message":"Bad reference"}` },
		}, bankfeed.ErrDraftRefused},
		"down": {map[string]func([]byte) (int, string){
			"GET /payment-drafts": func([]byte) (int, string) { return http.StatusBadGateway, `` },
		}, bankfeed.ErrFailed},
	} {
		l, _ := draftServer(t, tc.routes)
		d := twoSuppliers
		d.Payments = d.Payments[:1]
		if _, err := l.CreateDraft(context.Background(), bankfeed.KeyAccess{Key: key}, d); !errors.Is(err, tc.want) {
			t.Errorf("%s: CreateDraft() = %v, want %v", name, err, tc.want)
		}
	}
}

func equalJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
