package suppliers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gensuppliers "github.com/adirkuhn/commerceos/api/suppliers"
	"github.com/adirkuhn/commerceos/domain/parties"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
)

type stubDedupe struct {
	pairs      []parties.Pair
	err        error
	kind       parties.Kind
	keep, drop string
}

func (s *stubDedupe) Duplicates(_ context.Context, kind parties.Kind) ([]parties.Pair, error) {
	s.kind = kind
	return s.pairs, s.err
}
func (s *stubDedupe) MergeSuppliers(_ context.Context, keepID, dropID string) error {
	s.keep, s.drop = keepID, dropID
	return s.err
}

func TestListSupplierDuplicates(t *testing.T) {
	d := &stubDedupe{pairs: []parties.Pair{{Keep: parties.Party{ID: "s-1"}, Drop: parties.Party{ID: "s-2"},
		Reasons: []parties.Reason{parties.ByVAT, parties.ByNamePostcode}, Strong: true}}}
	h := getHandler(&stubGetSupplier{}).WithDedupe(d)
	w := doRequest(newTestRouter(h), http.MethodGet, "/api/v1/suppliers/duplicates", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, parties.Supplier, d.kind)
	var body gensuppliers.SupplierDuplicateListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, *body.Data, 1)
	assert.Equal(t, []gensuppliers.PartyReason{"vat", "name_postcode"}, (*body.Data)[0].Reasons)
}

func TestMergeSuppliers(t *testing.T) {
	d := &stubDedupe{}
	h := getHandler(&stubGetSupplier{out: &suppliersDomain.Supplier{ID: "s-1", Name: "Groothandel"}}).WithDedupe(d)
	w := doRequest(newTestRouter(h), http.MethodPost, "/api/v1/suppliers/s-1/merge", map[string]any{"duplicate_id": "s-2"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "s-1", d.keep)
	assert.Equal(t, "s-2", d.drop)

	h = getHandler(&stubGetSupplier{}).WithDedupe(&stubDedupe{err: parties.ErrMergeLocked})
	w = doRequest(newTestRouter(h), http.MethodPost, "/api/v1/suppliers/s-1/merge", map[string]any{"duplicate_id": "s-2"})
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "PARTY_MERGE_LOCKED")
	h = getHandler(&stubGetSupplier{}).WithDedupe(&stubDedupe{err: suppliersDomain.ErrSupplierNotFound})
	w = doRequest(newTestRouter(h), http.MethodPost, "/api/v1/suppliers/s-1/merge", map[string]any{"duplicate_id": "s-2"})
	assert.Equal(t, http.StatusNotFound, w.Code)
}
