package tax_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gentax "github.com/adirkuhn/commerceos/api/tax"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	taxDomain "github.com/adirkuhn/commerceos/domain/tax"
	taxhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/tax"
)

func init() { gin.SetMode(gin.TestMode) }

type stubUpsertExternalTaxClassLink struct {
	out      *taxDomain.ExternalTaxClassLink
	err      error
	gotInput apptax.UpsertExternalTaxClassLinkInput
}

func (s *stubUpsertExternalTaxClassLink) Execute(_ context.Context, in apptax.UpsertExternalTaxClassLinkInput) (*taxDomain.ExternalTaxClassLink, error) {
	s.gotInput = in
	if s.err != nil {
		return nil, s.err
	}
	if s.out != nil {
		return s.out, nil
	}
	return &taxDomain.ExternalTaxClassLink{ID: "link-1", Provider: in.Provider, ExternalSlug: in.ExternalSlug, VATCodeID: in.VATCodeID}, nil
}

type stubDeleteExternalTaxClassLink struct {
	err   error
	gotID string
}

func (s *stubDeleteExternalTaxClassLink) Execute(_ context.Context, id string) error {
	s.gotID = id
	return s.err
}

type stubListExternalTaxClassLinks struct {
	out []taxDomain.ExternalTaxClassLink
	err error
}

func (s *stubListExternalTaxClassLinks) Execute(_ context.Context) ([]taxDomain.ExternalTaxClassLink, error) {
	return s.out, s.err
}

func newTestHandlerWithLinks(upsert *stubUpsertExternalTaxClassLink, del *stubDeleteExternalTaxClassLink, list *stubListExternalTaxClassLinks) *taxhandler.Handler {
	return taxhandler.NewHandler(upsert, del, list)
}

func newTestRouter(h *taxhandler.Handler) *gin.Engine {
	r := gin.New()
	gentax.RegisterHandlers(r.Group("/api/v1"), h)
	return r
}

func doRequest(rg *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	rg.ServeHTTP(w, req)
	return w
}

func TestListExternalTaxClassLinksHandler_returnsTheList(t *testing.T) {
	list := &stubListExternalTaxClassLinks{out: []taxDomain.ExternalTaxClassLink{{ID: "link-1", Provider: "woocommerce", ExternalSlug: "reduced-rate", VATCodeID: "code-1"}}}
	h := newTestHandlerWithLinks(&stubUpsertExternalTaxClassLink{}, &stubDeleteExternalTaxClassLink{}, list)
	w := doRequest(newTestRouter(h), http.MethodGet, "/api/v1/tax/external-links", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "reduced-rate")
}

func TestUpsertExternalTaxClassLinkHandler_success(t *testing.T) {
	upsert := &stubUpsertExternalTaxClassLink{}
	h := newTestHandlerWithLinks(upsert, &stubDeleteExternalTaxClassLink{}, &stubListExternalTaxClassLinks{})
	w := doRequest(newTestRouter(h), http.MethodPut, "/api/v1/tax/external-links", map[string]any{
		"provider": "woocommerce", "external_slug": "reduced-rate", "vat_code_id": "code-1",
	})

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "woocommerce", upsert.gotInput.Provider)
	assert.Equal(t, "code-1", upsert.gotInput.VATCodeID)
}

func TestUpsertExternalTaxClassLinkHandler_unknownVATCode(t *testing.T) {
	upsert := &stubUpsertExternalTaxClassLink{err: taxDomain.ErrUnknownVATCode}
	h := newTestHandlerWithLinks(upsert, &stubDeleteExternalTaxClassLink{}, &stubListExternalTaxClassLinks{})
	w := doRequest(newTestRouter(h), http.MethodPut, "/api/v1/tax/external-links", map[string]any{
		"provider": "woocommerce", "external_slug": "reduced-rate", "vat_code_id": "missing",
	})

	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestDeleteExternalTaxClassLinkHandler_success(t *testing.T) {
	deleteLink := &stubDeleteExternalTaxClassLink{}
	h := newTestHandlerWithLinks(&stubUpsertExternalTaxClassLink{}, deleteLink, &stubListExternalTaxClassLinks{})
	w := doRequest(newTestRouter(h), http.MethodDelete, "/api/v1/tax/external-links/link-1", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "link-1", deleteLink.gotID)
}

func TestDeleteExternalTaxClassLinkHandler_notFound(t *testing.T) {
	deleteLink := &stubDeleteExternalTaxClassLink{err: taxDomain.ErrExternalTaxClassLinkNotFound}
	h := newTestHandlerWithLinks(&stubUpsertExternalTaxClassLink{}, deleteLink, &stubListExternalTaxClassLinks{})
	w := doRequest(newTestRouter(h), http.MethodDelete, "/api/v1/tax/external-links/missing", nil)

	require.Equal(t, http.StatusNotFound, w.Code)
}
