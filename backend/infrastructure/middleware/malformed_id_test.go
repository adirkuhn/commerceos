package middleware_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

const validID = "2c0f9e65-ca41-40f4-ad0a-f10f10e98709"

// newMalformedIDRouter answers 200 from every route, so any other status
// comes from the middleware itself.
func newMalformedIDRouter() *gin.Engine {
	r := gin.New()
	r.Use(middleware.RejectMalformedIDs())
	ok := func(c *gin.Context) { c.String(http.StatusOK, "reached") }
	r.GET("/customers/:id", ok)
	r.GET("/products/:productId/skus/:skuId", ok)
	r.GET("/orders/:orderID", ok)
	r.GET("/iam/groups/:id/members/:user_id", ok)
	r.GET("/dead-letters/:stream/:seq", ok)
	r.GET("/store/:key/:lang", ok)
	r.GET("/connections/:id/provider-webhooks/:webhookId", ok)
	return r
}

func serveMalformedID(r *gin.Engine, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func TestRejectMalformedIDs_malformedIDParamIsNotFound(t *testing.T) {
	r := newMalformedIDRouter()
	for _, path := range []string{
		"/customers/c1",
		"/customers/not-a-uuid",
		"/products/" + validID + "/skus/abc",
		"/products/abc/skus/" + validID,
		"/orders/123",
	} {
		w := serveMalformedID(r, path)

		require.Equal(t, http.StatusNotFound, w.Code, path)
		var body middleware.APIResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), path)
		require.NotNil(t, body.Error, path)
		assert.Equal(t, middleware.CodeNotFound, body.Error.Code, path)
	}
}

func TestRejectMalformedIDs_validIDsReachTheHandler(t *testing.T) {
	r := newMalformedIDRouter()
	for _, path := range []string{
		"/customers/" + validID,
		"/products/" + validID + "/skus/" + validID,
		"/orders/" + validID,
	} {
		w := serveMalformedID(r, path)

		assert.Equal(t, http.StatusOK, w.Code, path)
	}
}

// Parameters that are not uuids by design (lm2 user ids, NATS stream
// names and sequence numbers, shop keys, a provider's own webhook id) are
// left alone.
func TestRejectMalformedIDs_leavesOtherParamsAlone(t *testing.T) {
	r := newMalformedIDRouter()
	for _, path := range []string{
		"/iam/groups/" + validID + "/members/lm2-user-42",
		"/dead-letters/WEBHOOKS/17",
		"/store/my-shop/nl",
		"/connections/" + validID + "/provider-webhooks/42",
	} {
		w := serveMalformedID(r, path)

		assert.Equal(t, http.StatusOK, w.Code, path)
	}
}
