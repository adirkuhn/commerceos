package invoices_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// dedupeStub is the invoice service that also lists and merges invoices
// stored twice.
type dedupeStub struct {
	stubService
	pairs  []invoices.Pair
	merged [2]string
}

func (s *dedupeStub) SuspectedDuplicates(context.Context) ([]invoices.Pair, error) {
	return s.pairs, s.err
}

func (s *dedupeStub) Merge(_ context.Context, keepID, dropID string) (*invoices.Invoice, error) {
	s.merged = [2]string{keepID, dropID}
	return s.result("merge")
}

func TestListInvoiceDuplicates(t *testing.T) {
	own := invoices.Stored{Invoice: issued(), Payments: 1, PaidMinor: 2725, Sends: 1,
		Sources: []invoices.SourceRef{{Source: invoices.SourceOrder, ExternalID: "o1"}}}
	ext := invoices.Stored{Invoice: issued(), Sources: []invoices.SourceRef{{Source: invoices.SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "7"},
		{Source: invoices.SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "8"}}}
	ext.ID, ext.External = "inv-2", true
	ext.File = &invoices.ExternalFile{Name: "2026-0001.pdf"}
	s := &dedupeStub{pairs: []invoices.Pair{{Keep: own, Drop: ext, Reasons: []invoices.Reason{invoices.SameNumber}, Strong: true}}}

	w := serveWith(s, http.MethodGet, "/api/v1/invoices/duplicates", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body geninvoices.InvoiceDuplicatePairListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data, 1)
	p := body.Data[0]
	assert.True(t, p.Strong)
	assert.Equal(t, []geninvoices.InvoiceDuplicateReason{"same_number"}, p.Reasons)
	assert.Equal(t, "inv-1", p.Keep.Id)
	assert.Equal(t, int64(2725), p.Keep.GrossMinor)
	assert.Equal(t, 1, p.Keep.Sends)
	assert.Equal(t, []geninvoices.InvoiceDuplicateSource{"order"}, p.Keep.Sources)
	assert.Equal(t, []geninvoices.InvoiceDuplicateSource{"bookkeeping_import"}, p.Drop.Sources, "a source once")
	assert.Equal(t, "2026-0001.pdf", p.Drop.OriginalName)
	assert.True(t, p.Drop.External)
}

func TestListInvoiceDuplicates_WithoutDedupeIsEmpty(t *testing.T) {
	w := serve(&stubService{}, http.MethodGet, "/api/v1/invoices/duplicates", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":[]}`, w.Body.String())
}

func TestMergeInvoices(t *testing.T) {
	s := &dedupeStub{stubService: stubService{inv: issued()}}
	w := serveWith(s, http.MethodPost, "/api/v1/invoices/inv-1/merge", map[string]string{"duplicate_id": "inv-2"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, [2]string{"inv-1", "inv-2"}, s.merged)
	assert.Equal(t, "2026-0001", decode(t, w).Number)
}

func TestMergeInvoices_Errors(t *testing.T) {
	tests := []struct {
		err  error
		body any
		code int
		want string
	}{
		{nil, map[string]string{}, http.StatusUnprocessableEntity, "VALIDATION_ERROR"},
		{fmt.Errorf("mergeInvoices: %w", invoices.ErrMergeIssued), map[string]string{"duplicate_id": "b"}, http.StatusConflict, "INVOICE_MERGE_ISSUED"},
		{fmt.Errorf("mergeInvoices: %w", invoices.ErrMergeLocked), map[string]string{"duplicate_id": "b"}, http.StatusConflict, "INVOICE_MERGE_LOCKED"},
		{fmt.Errorf("mergeInvoices: %w", invoices.ErrMergeOverpaid), map[string]string{"duplicate_id": "b"}, http.StatusConflict, "INVOICE_MERGE_OVERPAID"},
		{fmt.Errorf("mergeInvoices: %w", invoices.ErrMergeSame), map[string]string{"duplicate_id": "b"}, http.StatusUnprocessableEntity, "INVOICE_MERGE_SAME"},
		{fmt.Errorf("mergeInvoices: %w", invoices.ErrNotFound), map[string]string{"duplicate_id": "b"}, http.StatusNotFound, "NOT_FOUND"},
	}
	for _, tc := range tests {
		t.Run(tc.want, func(t *testing.T) {
			w := serveWith(&dedupeStub{stubService: stubService{err: tc.err}}, http.MethodPost, "/api/v1/invoices/a/merge", tc.body)
			assert.Equal(t, tc.code, w.Code, w.Body.String())
			assert.Contains(t, w.Body.String(), tc.want)
		})
	}
}
