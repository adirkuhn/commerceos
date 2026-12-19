package pms_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genpms "github.com/adirkuhn/commerceos/api/pms"
	apppms "github.com/adirkuhn/commerceos/application/pms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

func TestCreateSimpleProduct_passesProductVariantAndSKU(t *testing.T) {
	s := &stubs{createSimpleProduct: stubCreateSimpleProduct{out: &apppms.ProductDetail{
		Product: pmsDomain.Product{ID: "p1", Name: "Linen towel"},
		Variants: []apppms.VariantDetail{{Variant: pmsDomain.Variant{ID: "v1", ProductID: "p1", Name: "Linen towel"},
			SKUs: []pmsDomain.SKU{{ID: "s1", VariantID: "v1", SKUCode: "TOWEL-1"}}}},
	}}}
	w := doRequest(newTestRouter(s), http.MethodPost, "/api/v1/pms/products/simple", map[string]any{
		"name": "Linen towel", "status": "draft", "tags": []string{"bath"},
		"sku": map[string]any{"sku_code": "TOWEL-1", "barcode": " 123 ", "price_minor_units": 1250, "currency_code": "EUR",
			"status": "active", "unit_type": "unit", "tracks_expiry": true},
	})

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	in := s.createSimpleProduct.gotIn
	assert.Equal(t, "Linen towel", in.Product.Name)
	assert.Equal(t, pmsDomain.ProductStatusDraft, in.Product.Status)
	assert.Equal(t, []string{"bath"}, in.Product.Tags)
	require.NotNil(t, in.SKU)
	assert.Equal(t, "TOWEL-1", in.SKU.SKUCode)
	assert.Equal(t, " 123 ", in.SKU.Barcode)
	assert.Equal(t, int64(1250), in.SKU.PriceMinorUnits)
	assert.True(t, in.SKU.TracksExpiry)
	assert.Equal(t, pmsDomain.SKUUnitTypeUnit, in.SKU.UnitType)

	var resp genpms.ProductDetailResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.Data)
	assert.Equal(t, "p1", resp.Data.Product.Id)
	require.Len(t, resp.Data.Variants, 1)
	require.NotNil(t, resp.Data.Variants[0].Skus)
	assert.Equal(t, "TOWEL-1", (*resp.Data.Variants[0].Skus)[0].SkuCode)
}

func TestCreateSimpleProduct_withoutSKU(t *testing.T) {
	s := &stubs{createSimpleProduct: stubCreateSimpleProduct{out: &apppms.ProductDetail{
		Product: pmsDomain.Product{ID: "p1", Name: "Linen towel"},
	}}}
	w := doRequest(newTestRouter(s), http.MethodPost, "/api/v1/pms/products/simple", map[string]any{
		"name": "Linen towel", "status": "draft", "variant_name": "Default",
	})

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Nil(t, s.createSimpleProduct.gotIn.SKU)
	assert.Equal(t, "Default", s.createSimpleProduct.gotIn.VariantName)
}

func TestCreateSimpleProduct_duplicateSKUCodeIsCodedConflict(t *testing.T) {
	s := &stubs{createSimpleProduct: stubCreateSimpleProduct{err: pmsDomain.ErrDuplicateSKUCode}}
	w := doRequest(newTestRouter(s), http.MethodPost, "/api/v1/pms/products/simple", map[string]any{
		"name": "Linen towel", "status": "draft",
		"sku": map[string]any{"sku_code": "TOWEL-1", "price_minor_units": 1250, "currency_code": "EUR", "status": "active"},
	})

	require.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"SKU_CODE_TAKEN"`)
}

func TestCreateSimpleProduct_rejectsAMalformedBody(t *testing.T) {
	s := &stubs{}
	w := doRequest(newTestRouter(s), http.MethodPost, "/api/v1/pms/products/simple", "not an object")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

// QA5 (#232): the form's Idempotency-Key reaches the use case; a bad one
// is a coded 422.
func TestCreateSimpleProduct_passesTheIdempotencyKey(t *testing.T) {
	s := &stubs{createSimpleProduct: stubCreateSimpleProduct{out: &apppms.ProductDetail{Product: pmsDomain.Product{ID: "p1"}}}}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/pms/products/simple", strings.NewReader(`{"name":"Linen towel","status":"draft"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "form-1")
	w := httptest.NewRecorder()
	newTestRouter(s).ServeHTTP(w, req)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "form-1", s.createSimpleProduct.gotIn.IdempotencyKey)

	w = doRequest(newTestRouter(s), http.MethodPost, "/api/v1/pms/products/simple", map[string]any{"name": "Linen towel", "status": "draft"})
	require.Equal(t, http.StatusCreated, w.Code)
	assert.Empty(t, s.createSimpleProduct.gotIn.IdempotencyKey, "no key, none passed")
}

func TestCreateSimpleProduct_aBadKeyIsCoded422(t *testing.T) {
	s := &stubs{createSimpleProduct: stubCreateSimpleProduct{err: pmsDomain.ErrProductCreateKey}}
	w := doRequest(newTestRouter(s), http.MethodPost, "/api/v1/pms/products/simple", map[string]any{"name": "Linen towel", "status": "draft"})

	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"PRODUCT_CREATE_KEY"`)
}

// QA6 (#239): a key sent again with another request is a coded 422.
func TestCreateSimpleProduct_aReusedKeyIsCoded422(t *testing.T) {
	s := &stubs{createSimpleProduct: stubCreateSimpleProduct{err: pmsDomain.ErrProductCreateKeyReused}}
	w := doRequest(newTestRouter(s), http.MethodPost, "/api/v1/pms/products/simple", map[string]any{"name": "Linen towel", "status": "draft"})

	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"IDEMPOTENCY_KEY_REUSED"`)
}
