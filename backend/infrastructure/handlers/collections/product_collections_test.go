package collections_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

const productCollectionsPath = "/api/v1/pms/products/" + prodID + "/collections"

func TestProductCollections_listsTheProductsCollections(t *testing.T) {
	s := &stub{}
	// A read: every role of the shop may see it.
	w := do(router(s), http.MethodGet, productCollectionsPath, "", token(t, middleware.RoleCustomerUser))

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, prodID, s.gotProd)
	var body struct {
		Data []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, []map[string]any{{"id": colID, "name": "Sale", "type": "smart", "published": false}}, body.Data)
}

func TestProductCollections_needsALogin(t *testing.T) {
	assert.Equal(t, http.StatusUnauthorized, do(router(&stub{}), http.MethodGet, productCollectionsPath, "", "").Code)
}

func TestProductCollections_unknownProductIsNotFound(t *testing.T) {
	w := do(router(&stub{err: pmsDomain.ErrProductNotFound}), http.MethodGet, productCollectionsPath, "", token(t, middleware.RoleCustomerOwner))

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), `"PRODUCT_NOT_FOUND"`)
}

func TestProductCollections_otherErrorsAreInternal(t *testing.T) {
	w := do(router(&stub{err: assert.AnError}), http.MethodGet, productCollectionsPath, "", token(t, middleware.RoleCustomerOwner))

	assert.Equal(t, http.StatusInternalServerError, w.Code)
}
