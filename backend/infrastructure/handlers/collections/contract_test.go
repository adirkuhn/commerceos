package collections_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gencollections "github.com/adirkuhn/commerceos/api/collections"
	"github.com/adirkuhn/commerceos/domain/collections"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// routerValidated mounts the API behind its OpenAPI contract check, as
// cmd/api does.
func routerValidated(t *testing.T, s *stub) *gin.Engine {
	t.Helper()
	spec, err := gencollections.GetSpec()
	require.NoError(t, err)
	return routerWith(s, nil, middleware.OpenAPIValidator(spec))
}

// A whole collection as a PUT sends it; product_ids is added per case.
const wholeCollection = `"name":"Picks","slug":"picks","type":"manual","sort":"manual","description":null,"image_asset_id":null,
	"seo_title":null,"seo_description":null,"match":null,"rules":null,"published":null,"translations":null`

// #247 (1): a body the contract refuses answers in the standard envelope
// with VALIDATION_ERROR, not "HTTP 400" with a schema dump.
func TestCollections_contractRefusalIsTheEnvelope(t *testing.T) {
	s := &stub{}
	w := do(routerValidated(t, s), http.MethodPut, "/api/v1/collections/"+colID, `{"name":"Picks"}`, token(t, middleware.RoleCustomerOwner))

	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	var resp middleware.APIResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.Error, w.Body.String())
	assert.Nil(t, resp.Data)
	assert.Equal(t, "VALIDATION_ERROR", resp.Error.Code)
	assert.NotContains(t, resp.Error.Message, "CollectionUpdateInput", "no schema internals")
	assert.Contains(t, resp.Error.Detail, "is missing")
	assert.Nil(t, s.gotIDs, "nothing saved")
}

// #247 (3): an admin tab still on the bundle from before #246 sends no
// product_ids. That leaves the products as they are, like null.
func TestCollections_updateWithoutProductIDsLeavesTheProducts(t *testing.T) {
	s := &stub{gotIDs: []string{"untouched"}}
	w := do(routerValidated(t, s), http.MethodPut, "/api/v1/collections/"+colID, `{`+wholeCollection+`}`, token(t, middleware.RoleCustomerOwner))

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "Picks", s.gotDraft.Name, "the settings are saved")
	assert.Nil(t, s.gotIDs, "no product_ids: the products stay")
}

// #247 (4): a smart collection has no hand-picked products, so its
// product_ids is null in the answer whatever the request sent.
func TestCollections_smartCollectionAnswersNoProductIDs(t *testing.T) {
	owner := token(t, middleware.RoleCustomerOwner)
	for _, tc := range []struct{ method, path string }{
		{http.MethodPut, "/api/v1/collections/" + colID},
		{http.MethodPost, "/api/v1/collections"},
	} {
		s := &stub{} // its collection is smart
		body := strings.Replace(`{`+wholeCollection+`,"product_ids":[]}`, `"type":"manual"`, `"type":"smart"`, 1)
		w := do(routerValidated(t, s), tc.method, tc.path, body, owner)
		require.Less(t, w.Code, 300, "%s %s: %s", tc.method, tc.path, w.Body.String())

		var resp struct {
			Data map[string]json.RawMessage `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.Equal(t, `"`+string(collections.TypeSmart)+`"`, string(resp.Data["type"]))
		ids, sent := resp.Data["product_ids"]
		assert.True(t, !sent || string(ids) == "null", "%s %s: product_ids is %s", tc.method, tc.path, ids)
	}
}

// #247 (2): PUT /collections/:id/products is gone; the collection's own
// PUT sends its products.
func TestCollections_noSeparateProductsRoute(t *testing.T) {
	w := do(router(&stub{}), http.MethodPut, "/api/v1/collections/"+colID+"/products", `{"product_ids":[]}`, token(t, middleware.RoleCustomerOwner))
	assert.Equal(t, http.StatusNotFound, w.Code)
}
