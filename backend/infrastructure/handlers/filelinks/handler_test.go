package filelinks_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/contentdisposition"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/filelinks"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

var secret = []byte("test-secret")

const invoiceID = "0b7a3a8e-3b0e-4f7e-9d43-1c1f8f6f0a11"

func init() { gin.SetMode(gin.TestMode) }

// router is the API in small: the file's own route behind the JWT, and
// the links (making one behind it, opening one outside).
func router() *gin.Engine {
	r := gin.New()
	v1 := r.Group("/api/v1")
	v1.Use(middleware.JWT(secret))
	v1.GET("/invoices/:id/pdf", func(c *gin.Context) {
		claims := middleware.ClaimsFromGin(c)
		c.Header("Content-Disposition", contentdisposition.Format("inline", "Café Zé - 2026-1.pdf"))
		c.Data(http.StatusOK, "application/pdf", []byte("%PDF for "+claims.UserID+" "+c.Param("id")))
	})
	h := filelinks.NewHandler(secret, r.HandleContext)
	filelinks.RegisterPrivate(v1, h)
	filelinks.RegisterPublic(r.Group("/api/v1"), h)
	return r
}

func session(t *testing.T) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{
		UserID: "4f8c2a6e-9b1d-4e3a-8c7f-2d5b6a9e1f03", TenantID: "t1", Role: middleware.RoleCustomerUser,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
	}).SignedString(secret)
	require.NoError(t, err)
	return tok
}

func call(r *gin.Engine, method, path, token, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func makeLink(t *testing.T, r *gin.Engine, path, name string) string {
	t.Helper()
	w := call(r, http.MethodPost, "/api/v1/file-links", session(t), `{"path":"`+path+`","name":"`+name+`"}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var out struct {
		Data struct {
			Path      string    `json:"path"`
			ExpiresAt time.Time `json:"expires_at"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	assert.WithinDuration(t, time.Now().Add(filelinks.TTL), out.Data.ExpiresAt, 5*time.Second)
	return out.Data.Path
}

func TestFileLink_opensTheFileUnderItsNameWithoutTheHeader(t *testing.T) {
	r := router()
	link := makeLink(t, r, "/invoices/"+invoiceID+"/pdf", "Café Zé - 2026-1.pdf")
	assert.True(t, strings.HasSuffix(link, "/Caf%C3%A9%20Z%C3%A9%20-%202026-1.pdf"), "named by its last segment: %s", link)

	w := call(r, http.MethodGet, "/api/v1"+link, "", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "%PDF for 4f8c2a6e-9b1d-4e3a-8c7f-2d5b6a9e1f03 "+invoiceID, w.Body.String(), "as the user who made it")
	assert.Equal(t, `inline; filename="Cafe Ze - 2026-1.pdf"; filename*=UTF-8''Caf%C3%A9%20Z%C3%A9%20-%202026-1.pdf`, w.Header().Get("Content-Disposition"))
	assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
}

func TestFileLink_onlyADocumentsFile(t *testing.T) {
	r := router()
	for _, path := range []string{"/invoices/" + invoiceID, "/settings/company", "/invoices/" + invoiceID + "/pdf/../../x", "/iam/users", "invoices/" + invoiceID + "/pdf"} {
		w := call(r, http.MethodPost, "/api/v1/file-links", session(t), `{"path":"`+path+`","name":"a.pdf"}`)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, path)
		assert.Contains(t, w.Body.String(), "FILE_LINK_PATH_NOT_ALLOWED", path)
	}
	assert.Equal(t, http.StatusUnauthorized, call(r, http.MethodPost, "/api/v1/file-links", "", `{"path":"/invoices/`+invoiceID+`/pdf","name":"a.pdf"}`).Code)
}

func TestFileLink_aWrongOrExpiredTicketOpensNothing(t *testing.T) {
	r := router()
	w := call(r, http.MethodGet, "/api/v1/file-links/not-a-ticket/a.pdf", "", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "FILE_LINK_NOT_FOUND")

	// A session's own token is no ticket.
	w = call(r, http.MethodGet, "/api/v1/file-links/"+session(t)+"/a.pdf", "", "")
	assert.Equal(t, http.StatusNotFound, w.Code)

	from := middleware.Claims{UserID: "4f8c2a6e-9b1d-4e3a-8c7f-2d5b6a9e1f03", RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}
	expired, err := middleware.FileLinkToken(secret, &from, "/api/v1/invoices/"+invoiceID+"/pdf", time.Now().Add(-time.Second))
	require.NoError(t, err)
	w = call(r, http.MethodGet, "/api/v1/file-links/"+expired+"/a.pdf", "", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestFileLink_aTicketIsNoSession(t *testing.T) {
	r := router()
	link := makeLink(t, r, "/invoices/"+invoiceID+"/pdf", "a.pdf")
	ticket := strings.Split(strings.TrimPrefix(link, "/file-links/"), "/")[0]
	// As a bearer token it reads its own file, and makes no other link.
	assert.Equal(t, http.StatusOK, call(r, http.MethodGet, "/api/v1/invoices/"+invoiceID+"/pdf", ticket, "").Code)
	assert.Equal(t, http.StatusUnauthorized, call(r, http.MethodPost, "/api/v1/file-links", ticket, `{"path":"/quotes/`+invoiceID+`/pdf","name":"a.pdf"}`).Code)
}
