package suppliers_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	supplierhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/suppliers"
)

type stubGetSupplier struct {
	out *suppliersDomain.Supplier
	err error
	got string
}

func (s *stubGetSupplier) Execute(_ context.Context, id string) (*suppliersDomain.Supplier, error) {
	s.got = id
	return s.out, s.err
}

func getHandler(get *stubGetSupplier) *supplierhandler.Handler {
	return supplierhandler.NewHandler(&stubListSuppliers{}, get, &stubCreateSupplier{}, &stubUpdateSupplier{}, &stubDeleteSupplier{})
}

func TestGetSupplierHandler_returnsTheSupplier(t *testing.T) {
	get := &stubGetSupplier{out: &suppliersDomain.Supplier{ID: "supplier-1", Name: "Acme Foods"}}
	w := doRequest(newTestRouter(getHandler(get)), http.MethodGet, "/api/v1/suppliers/supplier-1", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "supplier-1", get.got)
	assert.Contains(t, w.Body.String(), "Acme Foods")
}

func TestGetSupplierHandler_notFound(t *testing.T) {
	w := doRequest(newTestRouter(getHandler(&stubGetSupplier{err: suppliersDomain.ErrSupplierNotFound})), http.MethodGet, "/api/v1/suppliers/nope", nil)

	require.Equal(t, http.StatusNotFound, w.Code)
}
