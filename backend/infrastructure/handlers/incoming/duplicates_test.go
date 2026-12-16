package incoming_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genincoming "github.com/adirkuhn/commerceos/api/incoming"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

func TestCreate_AFileStoredAlreadyAnswersThatDocument(t *testing.T) {
	svc := newFake()
	svc.stored = "d1"
	w := multipartReq(router(svc), "/api/v1/incoming-documents", map[string]string{"kind": "purchase_invoice"}, map[string]string{"a.pdf": "%PDF-1"})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genincoming.IncomingUploadResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.True(t, resp.AlreadyStored)
	assert.Equal(t, "d1", resp.Data.Id)
}

func TestCreate_NewIsNotStoredAlready(t *testing.T) {
	w := multipartReq(router(newFake()), "/api/v1/incoming-documents", map[string]string{"kind": "receipt"}, map[string]string{"a.pdf": "%PDF-1"})
	require.Equal(t, http.StatusCreated, w.Code)
	assert.Contains(t, w.Body.String(), `"already_stored":false`)
}

func TestListDuplicates(t *testing.T) {
	svc := newFake()
	keep := incoming.Stored{Document: incoming.Document{ID: "k", Kind: incoming.PurchaseInvoice, Status: incoming.Booked, SupplierName: "Beispiel GmbH",
		Reference: "F-1", DocumentDate: &day, Currency: "EUR", Lines: []incoming.Line{{QuantityMilli: 1000, UnitPriceMinor: 1210}},
		Attachments: []incoming.Attachment{{FileName: "f1.pdf", ContentType: "application/pdf", SHA256: "aaa", URL: "secret://x"}}},
		Sources: []incoming.SourceRef{{Source: incoming.SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "9"}}, Payments: 1, PaidMinor: 1210}
	drop := incoming.Stored{Document: incoming.Document{ID: "d", Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR",
		Attachments: []incoming.Attachment{{FileName: "scan.xml", ContentType: "application/xml", SHA256: "aaa"}}},
		Sources: []incoming.SourceRef{{Source: incoming.SourceEmail}}}
	svc.pairs = []incoming.Pair{{Keep: keep, Drop: drop, Reasons: []incoming.Reason{incoming.SameFile}, Strong: true}}

	w := do(router(svc), http.MethodGet, "/api/v1/incoming-documents/duplicates", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genincoming.IncomingDuplicatePairListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Data, 1)
	p := resp.Data[0]
	assert.True(t, p.Strong)
	assert.Equal(t, []genincoming.DuplicateReason{genincoming.SameFile}, p.Reasons)
	assert.Equal(t, int64(1210), p.Keep.GrossMinor)
	assert.Equal(t, 1, p.Keep.Payments)
	assert.True(t, p.Keep.HasPreview)
	assert.Equal(t, []genincoming.DuplicateSource{genincoming.BookkeepingImport}, p.Keep.Sources)
	assert.Equal(t, []string{"f1.pdf"}, p.Keep.Files)
	assert.False(t, p.Drop.HasPreview, "an XML file has no picture")
	assert.Zero(t, p.Drop.GrossMinor)
	assert.NotContains(t, w.Body.String(), "secret://", "storage urls stay inside")
	assert.NotContains(t, w.Body.String(), `"aaa"`, "hashes stay inside")
}

func TestMerge(t *testing.T) {
	svc := newFake()
	w := do(router(svc), http.MethodPost, "/api/v1/incoming-documents/d1/merge", map[string]any{"duplicate_id": "d2"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, [2]string{"d1", "d2"}, svc.merged)
	assert.Contains(t, w.Body.String(), `"id":"d1"`)
}

func TestMerge_Refusals(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
	}{
		{incoming.ErrMergeLocked, http.StatusConflict},
		{incoming.ErrMergeOverpaid, http.StatusConflict},
		{incoming.ErrMergePaymentsOnDraft, http.StatusConflict},
		{incoming.ErrMergeSameBatch, http.StatusConflict},
		{incoming.ErrMergeSame, http.StatusUnprocessableEntity},
		{incoming.ErrNotFound, http.StatusNotFound},
	} {
		svc := newFake()
		svc.mergeErr = fmt.Errorf("mergeIncoming: %w", tc.err)
		w := do(router(svc), http.MethodPost, "/api/v1/incoming-documents/d1/merge", map[string]any{"duplicate_id": "d2"})
		assert.Equal(t, tc.code, w.Code, tc.err.Error())
	}
	w := do(router(newFake()), http.MethodPost, "/api/v1/incoming-documents/d1/merge", map[string]any{})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestNotDuplicate(t *testing.T) {
	svc := newFake()

	w := do(router(svc), http.MethodPost, "/api/v1/incoming-documents/d1/not-duplicate", map[string]any{"other_id": "d2"})

	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, [2]string{"d1", "d2"}, svc.apart)
}

func TestNotDuplicate_Refusals(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
	}{
		{dedupe.ErrNotDuplicateSame, http.StatusUnprocessableEntity},
		{incoming.ErrNotFound, http.StatusNotFound},
	} {
		svc := newFake()
		svc.apartErr = fmt.Errorf("markIncomingNotDuplicate: %w", tc.err)
		w := do(router(svc), http.MethodPost, "/api/v1/incoming-documents/d1/not-duplicate", map[string]any{"other_id": "d2"})
		assert.Equal(t, tc.code, w.Code, tc.err.Error())
	}
	w := do(router(newFake()), http.MethodPost, "/api/v1/incoming-documents/d1/not-duplicate", map[string]any{})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}
