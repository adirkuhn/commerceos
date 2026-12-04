package search_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appsearch "github.com/adirkuhn/commerceos/application/search"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/journal"
	searchhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/search"
)

func TestGlobalSearchHandler_financialKinds(t *testing.T) {
	d := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	stub := &stubGlobalSearch{out: &appsearch.GlobalSearchResult{
		JournalEntries:    []journal.Entry{{ID: "je-1", Date: d, Description: "Rent March", Kind: journal.KindManual}},
		IncomingDocuments: []incoming.Document{{ID: "in-1", Kind: incoming.PurchaseInvoice, Status: incoming.Booked, Reference: "INV-77", SupplierName: "Beispiel GmbH", DocumentDate: &d}},
		BankTransactions:  []banking.Transaction{{ID: "tx-1", AccountID: "acc-1", BookingDate: d, AmountMinor: -12100, CounterpartyName: "Beispiel GmbH", Description: "INV-77"}},
	}}
	w := doRequest(newTestRouter(searchhandler.NewHandler(stub)), http.MethodGet, "/api/v1/search?q=inv")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var body struct {
		Data struct {
			JournalEntries    []map[string]any `json:"journal_entries"`
			IncomingDocuments []map[string]any `json:"incoming_documents"`
			BankTransactions  []map[string]any `json:"bank_transactions"`
			Products          []map[string]any `json:"products"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.JournalEntries, 1)
	assert.Equal(t, "2026-03-01", body.Data.JournalEntries[0]["date"])
	require.Len(t, body.Data.IncomingDocuments, 1)
	assert.Equal(t, "INV-77", body.Data.IncomingDocuments[0]["reference"])
	assert.Equal(t, "purchase_invoice", body.Data.IncomingDocuments[0]["kind"])
	require.Len(t, body.Data.BankTransactions, 1)
	assert.Equal(t, "acc-1", body.Data.BankTransactions[0]["account_id"])
	assert.EqualValues(t, -12100, body.Data.BankTransactions[0]["amount_minor"])
	assert.NotNil(t, body.Data.Products, "every kind is an array, empty or not")
}
