package incoming_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genincoming "github.com/adirkuhn/commerceos/api/incoming"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/parties"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
)

func (f *fakeSvc) Recognition(_ context.Context, id string) (*incoming.Recognition, error) {
	if id != "d1" {
		return nil, nil
	}
	total := int64(2420)
	return &incoming.Recognition{DocumentID: id, Status: incoming.ReadDone, Source: "ocr", ReadTotalMinor: &total, AIReads: 2,
		Marks: map[incoming.Field]incoming.Mark{incoming.FieldReference: incoming.MarkUnsure},
		Origins: map[incoming.Field]incoming.Origin{incoming.FieldReference: {Source: "ocr"},
			incoming.FieldSupplier: {Source: "ocr", Reason: incoming.ReasonSupplierMatch, Matched: []string{"iban"}}},
		LineOrigins: []incoming.LineOrigin{{Source: "ai", Category: incoming.FromEarlier, DocumentID: "d0"}},
		Touched:     []incoming.Field{incoming.FieldDueDate},
		Supplier:    incoming.ReadSupplier{Name: "Beispiel GmbH", IBAN: "NL91ABNA0417164300"}, LineChoice: f.choice}, nil
}

func (f *fakeSvc) ReadAgain(_ context.Context, id string) (*incoming.Recognition, error) {
	if id == "booked" {
		return nil, incoming.ErrNotDraft
	}
	return &incoming.Recognition{DocumentID: id, Status: incoming.ReadPending}, nil
}

func (f *fakeSvc) SupplierFromReading(_ context.Context, id, useID string) (*incoming.Document, error) {
	if id == "none" {
		return nil, incoming.ErrNoSupplierRead
	}
	if useID != "" && useID != "sup-po" {
		return nil, incoming.ErrSupplierNotSuggested
	}
	f.usedSupplier = &useID
	return f.doc(id)
}

func (f *fakeSvc) SupplierSuggestions(_ context.Context, id string) ([]parties.Party, error) {
	if id == "gone" {
		return nil, incoming.ErrNotFound
	}
	if id != "d1" {
		return nil, nil
	}
	return []parties.Party{{ID: "sup-po", Keys: parties.Keys{Name: "Harbour Paper"}}}, nil
}

func (f *fakeSvc) Hints(_ context.Context, supplierID string, kind incoming.Kind) (*appincoming.SupplierHints, error) {
	if supplierID == "gone" {
		return nil, suppliersDomain.ErrSupplierNotFound
	}
	term := 30
	return &appincoming.SupplierHints{PaymentTermDays: &term, Memory: incoming.SupplierMemory{
		Usual: &incoming.Remembered{LedgerAccountID: ptr("acc-1"), DocumentID: "d0"},
		Lines: map[string]incoming.Remembered{"paper": {VATCodeID: ptr("p21")}},
	}}, nil
}

func TestGetIncomingDocument_CarriesItsReading(t *testing.T) {
	w := do(router(newFake()), http.MethodGet, "/api/v1/incoming-documents/d1", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body genincoming.IncomingDocumentResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	r := body.Data.Reading
	require.NotNil(t, r)
	assert.Equal(t, genincoming.ReadingStatus("done"), r.Status)
	assert.Equal(t, genincoming.Mark("unsure"), r.Marks["reference"])
	assert.Equal(t, []string{"due_date"}, r.Touched)
	assert.Equal(t, []string{"iban"}, r.Origins["supplier"].Matched)
	assert.Equal(t, genincoming.FieldOriginReason("supplier_match"), r.Origins["supplier"].Reason)
	assert.NotNil(t, r.Origins["reference"].Words, "lists are never null")
	require.Len(t, r.LineOrigins, 1)
	assert.Equal(t, genincoming.LineOriginSource("ai"), r.LineOrigins[0].Source)
	assert.Equal(t, "d0", *r.LineOrigins[0].DocumentId)
	assert.Equal(t, "NL91ABNA0417164300", *r.Supplier.Iban)
	assert.Equal(t, int64(2420), *r.ReadTotalMinor)
	assert.Equal(t, 2, r.AiReads, "how often the AI connection read the document")
	assert.Equal(t, incoming.MaxAIReads, r.AiReadsMax, "and how often it may")
}

func TestReadAgain(t *testing.T) {
	r := router(newFake())
	w := do(r, http.MethodPost, "/api/v1/incoming-documents/d1/read", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"status":"pending"`)

	assert.Equal(t, http.StatusConflict, do(r, http.MethodPost, "/api/v1/incoming-documents/booked/read", nil).Code)
}

func TestSupplierFromReading(t *testing.T) {
	r := router(newFake())
	assert.Equal(t, http.StatusOK, do(r, http.MethodPost, "/api/v1/incoming-documents/d1/supplier-from-reading", nil).Code)
	w := do(r, http.MethodPost, "/api/v1/incoming-documents/none/supplier-from-reading", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "INCOMING_NO_SUPPLIER_READ")
}

// The sender read may be a supplier here of the same name: it is offered,
// and taken only when the user picks it.
func TestSupplierSuggestions(t *testing.T) {
	f := newFake()
	r := router(f)
	w := do(r, http.MethodGet, "/api/v1/incoming-documents/d1/supplier-suggestions", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body genincoming.SupplierSuggestionsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, []genincoming.SupplierSuggestion{{Id: "sup-po", Name: "Harbour Paper"}}, body.Data)

	w = do(r, http.MethodGet, "/api/v1/incoming-documents/d2/supplier-suggestions", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":[]}`, w.Body.String(), "never null")
	assert.Equal(t, http.StatusNotFound, do(r, http.MethodGet, "/api/v1/incoming-documents/gone/supplier-suggestions", nil).Code)

	w = do(r, http.MethodPost, "/api/v1/incoming-documents/d1/supplier-from-reading", map[string]any{"supplier_id": "sup-po"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "sup-po", *f.usedSupplier)
	w = do(r, http.MethodPost, "/api/v1/incoming-documents/d1/supplier-from-reading", map[string]any{"supplier_id": "sup-other"})
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "INCOMING_SUPPLIER_NOT_SUGGESTED")
	assert.Equal(t, http.StatusOK, do(r, http.MethodPost, "/api/v1/incoming-documents/d1/supplier-from-reading", nil).Code)
	assert.Equal(t, "", *f.usedSupplier, "no body makes a new one, as before")
}

func TestSupplierHints(t *testing.T) {
	r := router(newFake())
	w := do(r, http.MethodGet, "/api/v1/incoming-supplier-hints/sup-1?kind=receipt", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body genincoming.SupplierHintsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, 30, *body.Data.PaymentTermDays)
	assert.Equal(t, "acc-1", *body.Data.Usual.LedgerAccountId)
	require.Len(t, body.Data.Lines, 1)
	assert.Equal(t, "paper", body.Data.Lines[0].DescriptionKey)

	assert.Equal(t, http.StatusNotFound, do(r, http.MethodGet, "/api/v1/incoming-supplier-hints/gone?kind=receipt", nil).Code)
}
