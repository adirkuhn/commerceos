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
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var secret = []byte("test-secret")

const invoiceID = "0b7a3a8e-3b0e-4f7e-9d43-1c1f8f6f0a11"

func init() { gin.SetMode(gin.TestMode) }

// Invoices of two tenants; a file route finds only its own tenant's
// (row security, in small).
const (
	tenantA, tenantB = "00000000-0000-4000-8000-0000000000a1", "00000000-0000-4000-8000-0000000000a2"
	otherInvoiceID   = "5d2e1c0b-7a4f-4b8e-9c3d-2f1e0a9b8c7d"
)

var invoicesOf = map[string]string{invoiceID: tenantA, otherInvoiceID: tenantB}

// router is the API in small: the files' own routes behind the JWT, and
// the links (making one behind it, opening one outside).
func router() *gin.Engine {
	r := gin.New()
	v1 := r.Group("/api/v1")
	v1.Use(middleware.JWT(secret))
	file := func(contentType, ext string) gin.HandlerFunc {
		return func(c *gin.Context) {
			claims := middleware.ClaimsFromGin(c)
			if invoicesOf[c.Param("id")] != tenant.IDFromContext(c.Request.Context()) {
				middleware.Fail(c, http.StatusNotFound, "INVOICE_NOT_FOUND", "invoice not found")
				return
			}
			c.Header("Content-Disposition", contentdisposition.Format("inline", "Café Zé - 2026-1"+ext))
			c.Data(http.StatusOK, contentType, []byte("file for "+claims.UserID+" "+c.Param("id")))
		}
	}
	v1.GET("/invoices/:id/pdf", file("application/pdf", ".pdf"))
	v1.GET("/invoices/:id/ubl", file("application/xml", ".xml"))
	v1.GET("/quotes/:id/pdf", func(c *gin.Context) {
		// What reaches the file's own route: its path, nothing more.
		c.String(http.StatusOK, "query=%q", c.Request.URL.RawQuery)
	})
	h := filelinks.NewHandler(secret, r)
	filelinks.RegisterPrivate(v1, h)
	filelinks.RegisterPublic(r.Group("/api/v1"), h)
	return r
}

func session(t *testing.T) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{
		UserID: "4f8c2a6e-9b1d-4e3a-8c7f-2d5b6a9e1f03", TenantID: tenantA, Role: middleware.RoleCustomerUser,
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
	assert.Equal(t, "file for 4f8c2a6e-9b1d-4e3a-8c7f-2d5b6a9e1f03 "+invoiceID, w.Body.String(), "as the user who made it")
	assert.Equal(t, `inline; filename="Cafe Ze - 2026-1.pdf"; filename*=UTF-8''Caf%C3%A9%20Z%C3%A9%20-%202026-1.pdf`, w.Header().Get("Content-Disposition"))
	assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	// A browser's PDF viewer does not run in a sandboxed document.
	assert.Empty(t, w.Header().Get("Content-Security-Policy"))
}

func TestFileLink_anythingButAPDFIsSandboxed(t *testing.T) {
	r := router()
	link := makeLink(t, r, "/invoices/"+invoiceID+"/ubl", "Café Zé - 2026-1.xml")

	w := call(r, http.MethodGet, "/api/v1"+link, "", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "application/xml", w.Header().Get("Content-Type"))
	assert.Equal(t, "sandbox", w.Header().Get("Content-Security-Policy"))
}

func TestFileLink_anotherTenantsDocumentIsNotFound(t *testing.T) {
	r := router()
	link := makeLink(t, r, "/invoices/"+otherInvoiceID+"/pdf", "a.pdf")

	w := call(r, http.MethodGet, "/api/v1"+link, "", "")

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "INVOICE_NOT_FOUND")
	assert.NotContains(t, w.Body.String(), "file for")
}

func TestFileLink_aSessionTokenWithAPathOpensNothing(t *testing.T) {
	// Signed with the session secret, as lm2 could: not a link's ticket.
	forged, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{
		UserID: "4f8c2a6e-9b1d-4e3a-8c7f-2d5b6a9e1f03", TenantID: tenantA, Path: "/api/v1/invoices/" + invoiceID + "/pdf",
		RegisteredClaims: jwt.RegisteredClaims{Audience: jwt.ClaimStrings{"file-link"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))},
	}).SignedString(secret)
	require.NoError(t, err)

	w := call(router(), http.MethodGet, "/api/v1/file-links/"+forged+"/a.pdf", "", "")

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "FILE_LINK_NOT_FOUND")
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
	assert.Equal(t, http.StatusUnauthorized, call(r, http.MethodGet, "/api/v1/invoices/"+invoiceID+"/ubl", ticket, "").Code, "another file of the same invoice")

	// Spellings of its path: the same file, or nothing.
	for _, path := range []string{
		"/api/v1/invoices%2F" + invoiceID + "%2Fpdf",
		"/api/v1/invoices/" + invoiceID + "/pdf/",
		"/api/v1/invoices/" + invoiceID + "/./pdf",
		"/api/v1/invoices/" + invoiceID + "/ubl/../pdf",
	} {
		w := call(r, http.MethodGet, path, ticket, "")
		if w.Code == http.StatusOK {
			assert.Equal(t, "file for 4f8c2a6e-9b1d-4e3a-8c7f-2d5b6a9e1f03 "+invoiceID, w.Body.String(), path)
			continue
		}
		assert.NotContains(t, w.Body.String(), "file for", path)
		assert.Contains(t, []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusMovedPermanently, http.StatusTemporaryRedirect}, w.Code, path)
	}
}

func TestFileLink_theFilesRouteGetsOnlyTheSignedPath(t *testing.T) {
	r := router()
	link := makeLink(t, r, "/quotes/"+invoiceID+"/pdf", "a.pdf")

	w := call(r, http.MethodGet, "/api/v1"+link+"?x=1&layout=other", "", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, `query=""`, w.Body.String())
}

// The private files of purchasing, stock and courier payments open in a
// tab by a link, as a sales document's files do.
func TestFileLink_privateFilesOfOtherModules(t *testing.T) {
	r := router()
	for _, path := range []string{
		"/procurement/purchase-order-documents/" + invoiceID + "/file",
		"/procurement/receiving-records/" + invoiceID + "/invoice-file",
		"/inventory/discards/" + invoiceID + "/photo",
		"/deliveries/payouts/" + invoiceID + "/files/" + otherInvoiceID,
	} {
		w := call(r, http.MethodPost, "/api/v1/file-links", session(t), `{"path":"`+path+`","name":"a.pdf"}`)
		assert.Equal(t, http.StatusCreated, w.Code, path)
	}
	for _, path := range []string{
		"/procurement/purchase-order-documents/" + invoiceID,
		"/procurement/purchase-order-documents/" + invoiceID + "/file/x",
		"/procurement/receiving-records/" + invoiceID + "/invoice-file/../complete",
		"/inventory/discards/" + invoiceID + "/photo/",
		"/deliveries/payouts/" + invoiceID + "/files",
		"/deliveries/payouts/" + invoiceID + "/files/" + otherInvoiceID + "/x",
		"/inventory/discards/not-a-uuid-not-a-uuid-not-a-uuid-xxxx/photo/../../../iam/users",
	} {
		w := call(r, http.MethodPost, "/api/v1/file-links", session(t), `{"path":"`+path+`","name":"a.pdf"}`)
		assert.Contains(t, w.Body.String(), "FILE_LINK_PATH_NOT_ALLOWED", path)
	}
}
