package bank_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// matchCalls records what the handler asked the matching service.
var lastLink appbanking.LinkInput

func (f *fakeSvc) GetMatches(_ context.Context, id string) (*appbanking.Matches, error) {
	t, ok := f.txs[id]
	if !ok {
		return nil, banking.ErrTransactionNotFound
	}
	return &appbanking.Matches{Transaction: t}, nil
}

func (f *fakeSvc) Suggest(_ context.Context, id string) (*appbanking.Suggestions, error) {
	due := day
	return &appbanking.Suggestions{
		Documents: []banking.Suggestion{{Candidate: banking.Candidate{Kind: banking.TargetInvoice, ID: "inv-1", Number: "2026-0001",
			OpenMinor: 1700, Currency: "EUR", DueDate: &due}, Score: 70, Reasons: []banking.Reason{banking.ReasonAmount, banking.ReasonRF}, Best: true}},
		Categories: []banking.CategoryUse{{LedgerAccountID: "cost-1", Times: 2}},
	}, nil
}

func (f *fakeSvc) Link(_ context.Context, id string, in appbanking.LinkInput) (*appbanking.Matches, error) {
	lastLink = in
	if in.InvoiceID == "missing" {
		return nil, invoices.ErrNotFound
	}
	if in.AmountMinor > 1700 {
		return nil, banking.ErrLinkTooMuch
	}
	t := f.txs[id]
	t.LinkedMinor = 1700
	m := &appbanking.Matches{Transaction: t, Payments: []banking.LinkedPayment{{Kind: banking.TargetInvoice, PaymentID: "p1",
		TargetID: in.InvoiceID, Label: "2026-0001", AmountMinor: 1700, Via: banking.ViaManual}}}
	if in.InvoiceID == "inv-locked" {
		open := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
		m.BookedOn = &open
	}
	return m, nil
}

func (f *fakeSvc) Unlink(_ context.Context, id string, in appbanking.UnlinkInput) (*appbanking.Matches, error) {
	if in.PaymentID == "nope" || in.AllocationID == "nope" {
		return nil, banking.ErrLinkNotFound
	}
	return &appbanking.Matches{Transaction: f.txs[id]}, nil
}

func (f *fakeSvc) GetPayout(_ context.Context, _, accountID string) (*appbanking.Payout, error) {
	if accountID != "acc-p" {
		return nil, banking.ErrInvalidProvider
	}
	return &appbanking.Payout{To: day, GrossMinor: 2000, FeeMinor: 300,
		Orders: []banking.ProviderOrder{{OrderID: "o1", Number: "CO-1", PaidAt: day, TotalMinor: 2000, Currency: "EUR"}}}, nil
}

var lastPayout appbanking.PayoutInput

func (f *fakeSvc) BookPayout(_ context.Context, id string, in appbanking.PayoutInput) (*appbanking.PayoutResult, error) {
	lastPayout = in
	switch {
	case in.ProviderAccountID != "acc-p":
		return nil, banking.ErrInvalidProvider
	case id == "tx-1":
		return nil, banking.ErrPayoutAlreadyBooked
	}
	t := f.txs[id]
	t.LinkedMinor = t.AmountMinor
	return &appbanking.PayoutResult{Split: banking.PayoutSplit{GrossMinor: 2000, FeeMinor: 300, NetMinor: 1700, Detail: banking.FeeEstimated},
		Matches: &appbanking.Matches{Transaction: t}}, nil
}

func (f *fakeSvc) PaidLinks(_ context.Context, ids []string) ([]banking.PaidLink, error) {
	var out []banking.PaidLink
	for _, id := range ids {
		out = append(out, banking.PaidLink{PaymentID: id, TransactionID: "tx-2", AccountID: "acc-1", AccountName: "Main", BookingDate: day})
	}
	return out, nil
}

func (f *fakeSvc) ListRules(context.Context) ([]banking.Rule, error) {
	return []banking.Rule{{ID: "r1", Name: "Fees", DescriptionContains: "fee", Active: true}}, nil
}

func (f *fakeSvc) CreateRule(_ context.Context, in banking.RuleInput) (*banking.Rule, error) {
	r, err := banking.NewRule("t", in, time.Now())
	if err != nil {
		return nil, err
	}
	r.ID = "r2"
	return r, nil
}

func (f *fakeSvc) UpdateRule(_ context.Context, id string, in banking.RuleInput) (*banking.Rule, error) {
	if id != "r1" {
		return nil, banking.ErrRuleNotFound
	}
	return f.CreateRule(context.Background(), in)
}

func (f *fakeSvc) DeleteRule(_ context.Context, id string) error {
	if id != "r1" {
		return banking.ErrRuleNotFound
	}
	return nil
}

func TestTransactionsCarryTheirMatchState(t *testing.T) {
	r := router(newFake())
	w := do(t, r, http.MethodGet, "/api/v1/bank-transactions?state=open", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"state":"unmatched"`)
	assert.Contains(t, w.Body.String(), `"linked_minor":0`)
}

func TestLinkAndUnlink(t *testing.T) {
	r := router(newFake())

	w := do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-2/matches", `{"invoice_id":"inv-1"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "inv-1", lastLink.InvoiceID)
	assert.Contains(t, w.Body.String(), `"state":"matched"`)
	assert.Contains(t, w.Body.String(), `"via":"manual"`)

	w = do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-2/matches", `{"ledger_account_id":"cost-1","amount_minor":5000}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_LINK_TOO_MUCH")

	w = do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-2/matches", `{"invoice_id":"missing"}`)
	assert.Equal(t, http.StatusNotFound, w.Code)

	w = do(t, r, http.MethodDelete, "/api/v1/bank-transactions/tx-2/matches/payments/p1", "")
	assert.Equal(t, http.StatusOK, w.Code)
	w = do(t, r, http.MethodDelete, "/api/v1/bank-transactions/tx-2/matches/allocations/nope", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}

// #303: a match on a transaction dated in a filed VAT period tells the
// first open day it is booked on; one on an open day does not.
func TestLink_bookedOnWhenTheDateIsLocked(t *testing.T) {
	r := router(newFake())

	w := do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-2/matches", `{"invoice_id":"inv-locked"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.JSONEq(t, `"2026-10-01"`, string(body.Data["booked_on"]))

	w = do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-2/matches", `{"invoice_id":"inv-1"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.NotContains(t, w.Body.String(), "booked_on")
}

func TestSuggestions(t *testing.T) {
	w := do(t, router(newFake()), http.MethodGet, "/api/v1/bank-transactions/tx-2/suggestions", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Data struct {
			Documents []struct {
				ID      string   `json:"id"`
				Reasons []string `json:"reasons"`
				Best    *bool    `json:"best"`
			} `json:"documents"`
			Categories []struct {
				LedgerAccountID string `json:"ledger_account_id"`
			} `json:"categories"`
			Rule      any   `json:"rule"`
			Providers []any `json:"providers"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.Documents, 1)
	assert.Equal(t, []string{"amount", "rf"}, body.Data.Documents[0].Reasons)
	require.NotNil(t, body.Data.Documents[0].Best)
	assert.True(t, *body.Data.Documents[0].Best)
	assert.Equal(t, "cost-1", body.Data.Categories[0].LedgerAccountID)
	assert.Nil(t, body.Data.Rule)
	assert.NotNil(t, body.Data.Providers)
}

func TestPayout(t *testing.T) {
	r := router(newFake())
	w := do(t, r, http.MethodGet, "/api/v1/bank-transactions/tx-2/payout?account_id=acc-p", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"fee_minor":300`)
	w = do(t, r, http.MethodGet, "/api/v1/bank-transactions/tx-2/payout?account_id=acc-1", "")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestBookPayout(t *testing.T) {
	r := router(newFake())
	w := do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-2/payout-booking", `{"provider_account_id":"acc-p","fee_minor":null}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"split":{"fee_detail":"estimated","fee_minor":300,"gross_minor":2000,"net_minor":1700}`)
	assert.Contains(t, w.Body.String(), `"state":"matched"`)
	assert.Nil(t, lastPayout.FeeMinor)

	w = do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-2/payout-booking", `{"provider_account_id":"acc-p","fee_minor":250}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, lastPayout.FeeMinor)
	assert.Equal(t, int64(250), *lastPayout.FeeMinor)

	w = do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-1/payout-booking", `{"provider_account_id":"acc-p","fee_minor":null}`)
	assert.Equal(t, http.StatusConflict, w.Code)
	w = do(t, r, http.MethodPost, "/api/v1/bank-transactions/tx-2/payout-booking", `{"provider_account_id":"acc-1","fee_minor":null}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestPaidLinks(t *testing.T) {
	w := do(t, router(newFake()), http.MethodGet, "/api/v1/bank-paid-links?payment_ids=p1,%20p2,,", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"payment_id":"p2"`)
	assert.Contains(t, w.Body.String(), `"account_name":"Main"`)
}

func TestRules(t *testing.T) {
	r := router(newFake())
	w := do(t, r, http.MethodGet, "/api/v1/bank-rules", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"name":"Fees"`)

	w = do(t, r, http.MethodPost, "/api/v1/bank-rules", `{"name":"Rent","active":true,"auto":true,"description_contains":"rent","ledger_account_id":"cost-1","direction":"out"}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"auto":true`)

	w = do(t, r, http.MethodPost, "/api/v1/bank-rules", `{"name":"Empty","active":true,"auto":false,"ledger_account_id":"cost-1"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_RULE_NO_CONDITION")

	w = do(t, r, http.MethodPut, "/api/v1/bank-rules/zz", `{"name":"x","active":true,"auto":false,"description_contains":"y","ledger_account_id":"c"}`)
	assert.Equal(t, http.StatusNotFound, w.Code)
	w = do(t, r, http.MethodDelete, "/api/v1/bank-rules/r1", "")
	assert.Equal(t, http.StatusNoContent, w.Code)
}
