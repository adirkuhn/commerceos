package suppliers_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/errs"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
)

func detailsBody() map[string]any {
	return map[string]any{
		"address_1": "Hoofdstraat 1", "address_2": "", "postcode": "1234 AB", "city": "Utrecht",
		"vat_number": "NL123456782B01", "kvk_number": "12345678", "iban": "NL91ABNA0417164300", "bic": "ABNANL2A",
	}
}

func TestCreateSupplierHandler_passesDetails(t *testing.T) {
	create := &stubCreateSupplier{}
	r := newTestRouter(newTestHandler(&stubListSuppliers{}, create, &stubUpdateSupplier{}, &stubDeleteSupplier{}))

	w := doRequest(r, http.MethodPost, "/api/v1/suppliers", map[string]any{"name": "Crème Supplies", "status": "active", "details": detailsBody()})

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, suppliersDomain.Details{
		Address1: "Hoofdstraat 1", Postcode: "1234 AB", City: "Utrecht",
		VATNumber: "NL123456782B01", KVKNumber: "12345678", IBAN: "NL91ABNA0417164300", BIC: "ABNANL2A",
	}, create.gotInput.Details)
}

func TestUpdateSupplierHandler_detailsLeftOutAreKept(t *testing.T) {
	update := &stubUpdateSupplier{}
	r := newTestRouter(newTestHandler(&stubListSuppliers{}, &stubCreateSupplier{}, update, &stubDeleteSupplier{}))

	w := doRequest(r, http.MethodPatch, "/api/v1/suppliers/supplier-1", map[string]any{"name": "Crème Supplies", "status": "active"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.False(t, update.gotInput.Details.Set)

	w = doRequest(r, http.MethodPatch, "/api/v1/suppliers/supplier-1", map[string]any{"name": "Crème Supplies", "status": "active", "details": detailsBody()})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.True(t, update.gotInput.Details.Set)
	assert.Equal(t, "Utrecht", update.gotInput.Details.Value.City)
}

func TestSupplierHandler_showsDetails(t *testing.T) {
	list := &stubListSuppliers{out: []suppliersDomain.Supplier{{ID: "supplier-1", Name: "Crème Supplies", Details: suppliersDomain.Details{City: "Utrecht"}}}}
	w := doRequest(newTestRouter(newTestHandler(list, &stubCreateSupplier{}, &stubUpdateSupplier{}, &stubDeleteSupplier{})), http.MethodGet, "/api/v1/suppliers", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"city":"Utrecht"`)
	assert.Contains(t, w.Body.String(), `"iban":""`)
}

func TestUpdateSupplierHandler_badBankDetailsAre422WithTheirCode(t *testing.T) {
	for _, domainErr := range []error{suppliersDomain.ErrInvalidIBAN, suppliersDomain.ErrInvalidBIC} {
		t.Run(domainErr.Error(), func(t *testing.T) {
			update := &stubUpdateSupplier{err: fmt.Errorf("updateSupplier: %w", domainErr)}
			r := newTestRouter(newTestHandler(&stubListSuppliers{}, &stubCreateSupplier{}, update, &stubDeleteSupplier{}))

			w := doRequest(r, http.MethodPatch, "/api/v1/suppliers/supplier-1", map[string]any{"name": "Crème Supplies", "status": "active"})

			require.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
			var body struct {
				Error struct{ Code string } `json:"error"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			code, _, _ := errs.CodeOf(domainErr)
			assert.Equal(t, code, body.Error.Code)
		})
	}
}
