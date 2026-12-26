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

var lastSearch appbanking.PaymentSearchInput

// firstOpen is where a match of a transaction in a locked period is booked.
var firstOpen = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func (f *fakeSvc) SearchPayments(_ context.Context, in appbanking.PaymentSearchInput) (*appbanking.PaymentSearch, error) {
	lastSearch = in
	switch in.InvoiceID {
	case "":
		return nil, banking.ErrSearchTarget
	case "missing":
		return nil, invoices.ErrNotFound
	case "paid":
		return nil, banking.ErrTargetNotOpen
	}
	tx := banking.Transaction{ID: "tx-9", AccountID: "acc-1", BookingDate: day, AmountMinor: 4210, CounterpartyName: "Example Buyer"}
	used := banking.Transaction{ID: "tx-8", AccountID: "acc-1", BookingDate: day, AmountMinor: 4210, LinkedMinor: 4210}
	return &appbanking.PaymentSearch{
		Target: appbanking.PaymentTarget{Kind: banking.TargetInvoice, ID: in.InvoiceID, Label: "2026-0042", Currency: "EUR", OpenMinor: 4210,
			MoneyIn: true, Waiting: []appbanking.WaitingPayment{{ID: "p-1", PaidOn: day, AmountMinor: 4210}}},
		Suggestions: []banking.TransactionSuggestion{{FoundTransaction: banking.FoundTransaction{Transaction: tx, AccountName: "Main", BookedOn: &firstOpen},
			Score: 50, Reasons: []banking.Reason{banking.ReasonAmount, banking.ReasonName}, Best: true}},
		Results: []banking.FoundTransaction{{Transaction: tx, AccountName: "Main", BookedOn: &firstOpen}, {Transaction: used, AccountName: "Main"}},
		Total:   2,
	}, nil
}

func TestSearchPayments(t *testing.T) {
	r := router(newFake())

	w := do(t, r, http.MethodGet, "/api/v1/bank-transactions/search?invoice_id=inv-1&q=buyer&from=2026-01-01&to=2026-12-31&amount_min=4000&amount_max=4500&page=2&per_page=10", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "inv-1", lastSearch.InvoiceID)
	assert.Equal(t, "buyer", lastSearch.Text)
	assert.Equal(t, int64(4000), *lastSearch.AmountMin)
	assert.Equal(t, int64(4500), *lastSearch.AmountMax)
	assert.Equal(t, "2026-01-01", lastSearch.From.Format("2006-01-02"))
	assert.Equal(t, 2, lastSearch.Page)
	assert.Equal(t, 10, lastSearch.PerPage)
	var body struct {
		Data struct {
			Target struct {
				OpenMinor int64 `json:"open_minor"`
				MoneyIn   bool  `json:"money_in"`
				Waiting   []struct {
					ID     string `json:"id"`
					PaidOn string `json:"paid_on"`
				} `json:"waiting_payments"`
			} `json:"target"`
			Suggestions []struct {
				Transaction struct {
					ID       string `json:"id"`
					Currency string `json:"currency"`
				} `json:"transaction"`
				AccountName string   `json:"account_name"`
				BookedOn    *string  `json:"booked_on"`
				Best        bool     `json:"best"`
				Reasons     []string `json:"reasons"`
			} `json:"suggestions"`
			Results []struct {
				Transaction struct {
					ID     string `json:"id"`
					Linked int64  `json:"linked_minor"`
					State  string `json:"state"`
				} `json:"transaction"`
				BookedOn *string `json:"booked_on"`
			} `json:"results"`
		} `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, int64(4210), body.Data.Target.OpenMinor)
	assert.True(t, body.Data.Target.MoneyIn)
	require.Len(t, body.Data.Target.Waiting, 1)
	assert.Equal(t, "2026-11-03", body.Data.Target.Waiting[0].PaidOn)
	require.Len(t, body.Data.Suggestions, 1)
	assert.Equal(t, "tx-9", body.Data.Suggestions[0].Transaction.ID)
	assert.Equal(t, "EUR", body.Data.Suggestions[0].Transaction.Currency)
	assert.Equal(t, "Main", body.Data.Suggestions[0].AccountName)
	assert.True(t, body.Data.Suggestions[0].Best)
	assert.Equal(t, []string{"amount", "name"}, body.Data.Suggestions[0].Reasons)
	require.Len(t, body.Data.Results, 2)
	assert.Equal(t, "matched", body.Data.Results[1].Transaction.State)
	require.NotNil(t, body.Data.Suggestions[0].BookedOn)
	assert.Equal(t, "2026-12-01", *body.Data.Suggestions[0].BookedOn, "booked on the first open day")
	require.NotNil(t, body.Data.Results[0].BookedOn)
	assert.Equal(t, "2026-12-01", *body.Data.Results[0].BookedOn)
	assert.Nil(t, body.Data.Results[1].BookedOn, "an open day: not there")
	assert.Equal(t, 2, body.Meta.Total)
}

func TestSearchPayments_Errors(t *testing.T) {
	r := router(newFake())

	w := do(t, r, http.MethodGet, "/api/v1/bank-transactions/search", "")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_SEARCH_TARGET")

	w = do(t, r, http.MethodGet, "/api/v1/bank-transactions/search?invoice_id=missing", "")
	assert.Equal(t, http.StatusNotFound, w.Code)

	w = do(t, r, http.MethodGet, "/api/v1/bank-transactions/search?invoice_id=paid", "")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "BANK_LINK_TARGET_NOT_OPEN")
}

func TestLinkAWaitingPayment(t *testing.T) {
	w := do(t, router(newFake()), http.MethodPost, "/api/v1/bank-transactions/tx-2/matches", `{"invoice_id":"inv-1","payment_id":"p-1"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "p-1", lastLink.PaymentID)
}
