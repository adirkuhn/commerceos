// Package filelinks serves file links (see api/filelinks's doc comment):
// a signed-in user makes one for a document's file, and a browser tab
// opens it without the Authorization header, under the file's name.
package filelinks

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	genfilelinks "github.com/adirkuhn/commerceos/api/filelinks"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// TTL is how long a link opens its file: long enough for the tab to load
// it, short enough that a link left in a history or a log is worthless.
const TTL = 2 * time.Minute

const apiPrefix = "/api/v1"

// files are the routes a link may open: the files of a sales document,
// and the private files kept with purchase orders, discards and courier
// payments.
var files = regexp.MustCompile(`^/(` +
	`invoices/[0-9a-f-]{36}/(pdf|ubl|original)|quotes/[0-9a-f-]{36}/pdf|sales-orders/[0-9a-f-]{36}/pdf|` +
	`procurement/purchase-order-documents/[0-9a-f-]{36}/file|procurement/receiving-records/[0-9a-f-]{36}/invoice-file|` +
	`inventory/discards/[0-9a-f-]{36}/photo|deliveries/payouts/[0-9a-f-]{36}/files/[0-9a-f-]{36}` +
	`)$`)

type Handler struct {
	secret []byte
	// api answers a request again through the whole router (the gin
	// engine), as the file's own route.
	api http.Handler
	now func() time.Time
}

var _ genfilelinks.ServerInterface = (*Handler)(nil)

// NewHandler signs links with a key derived from secret (the JWT's,
// middleware.FileLinkToken) and opens them through api, the router.
func NewHandler(secret []byte, api http.Handler) *Handler {
	return &Handler{secret: secret, api: api, now: time.Now}
}

func wrapper(h *Handler) *genfilelinks.ServerInterfaceWrapper {
	return &genfilelinks.ServerInterfaceWrapper{
		Handler: h,
		ErrorHandler: func(c *gin.Context, err error, status int) {
			middleware.FailErr(c, status, "VALIDATION_ERROR", err)
		},
	}
}

// RegisterPrivate mounts making a link on a JWT-protected group.
func RegisterPrivate(rg gin.IRouter, h *Handler) {
	rg.POST("/file-links", wrapper(h).CreateFileLink)
}

// RegisterPublic mounts opening a link on a group without the JWT.
func RegisterPublic(rg gin.IRouter, h *Handler) {
	rg.GET("/file-links/:ticket/:name", wrapper(h).OpenFileLink)
}

func (h *Handler) CreateFileLink(c *gin.Context) {
	var in genfilelinks.FileLinkInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if !files.MatchString(in.Path) {
		middleware.Fail(c, http.StatusUnprocessableEntity, "FILE_LINK_PATH_NOT_ALLOWED", "a link opens a document's file only")
		return
	}
	claims := middleware.ClaimsFromGin(c)
	if claims == nil {
		middleware.Fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "no claims in context")
		return
	}
	expires := h.now().Add(TTL)
	ticket, err := middleware.FileLinkToken(h.secret, claims, apiPrefix+in.Path, expires)
	if err != nil {
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL_ERROR", "could not make the link")
		return
	}
	// A slash would make the name two segments; the name is the file's
	// own, which has none.
	name := strings.NewReplacer("/", "-", `\`, "-").Replace(in.Name)
	c.JSON(http.StatusCreated, genfilelinks.FileLinkResponse{Data: genfilelinks.FileLink{
		Path: "/file-links/" + ticket + "/" + url.PathEscape(name), ExpiresAt: expires.UTC(),
	}})
}

// OpenFileLink answers as the file's own route, for the user who made the
// link: the ticket goes on as that request's token, which reads only that
// route (middleware.JWT), so the role guard, the module gates and the
// tenant's row security all apply as for the user.
func (h *Handler) OpenFileLink(c *gin.Context, ticket string, _ string) {
	claims, err := middleware.ParseFileLink(h.secret, ticket)
	if err != nil || !files.MatchString(strings.TrimPrefix(claims.Path, apiPrefix)) {
		middleware.Fail(c, http.StatusNotFound, "FILE_LINK_NOT_FOUND", "this link has expired; open the file again")
		return
	}
	req := c.Request.Clone(c.Request.Context())
	// Exactly the signed path: no query or fragment of the link's own.
	req.URL.Path, req.URL.RawPath, req.RequestURI = claims.Path, "", claims.Path
	req.URL.RawQuery, req.URL.ForceQuery, req.URL.Fragment, req.URL.RawFragment = "", false, "", ""
	req.Header.Set("Authorization", "Bearer "+ticket)
	// Opened in a tab: the file's own route is the only thing it shows.
	c.Header("Cache-Control", "private, no-store")
	c.Header("Referrer-Policy", "no-referrer")
	h.api.ServeHTTP(sandboxed{c.Writer}, req)
	c.Abort()
}

// sandboxed answers with Content-Security-Policy: sandbox, as uploaded
// files are (handlers/incoming), unless the answer is a PDF: a browser's
// PDF viewer does not run in a sandboxed document, so a PDF is opened as
// the file's own route serves it (nosniff, its own type).
type sandboxed struct{ http.ResponseWriter }

func (w sandboxed) WriteHeader(status int) {
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "application/pdf") {
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	w.ResponseWriter.WriteHeader(status)
}
