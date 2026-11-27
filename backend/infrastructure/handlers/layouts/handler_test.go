package layouts_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genlayouts "github.com/adirkuhn/commerceos/api/layouts"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/layouts"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/layouts"
)

func init() { gin.SetMode(gin.TestMode) }

const layoutID = "7b1e2c3d-4f5a-4b6c-8d7e-9f0a1b2c3d4e"

var stamp = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

type stub struct {
	gotID    string
	gotInput layouts.Input
	out      *layouts.Layout
	list     []layouts.Layout
	err      error
}

func (s *stub) List(context.Context) ([]layouts.Layout, error) { return s.list, s.err }
func (s *stub) Get(_ context.Context, id string) (*layouts.Layout, error) {
	s.gotID = id
	return s.out, s.err
}
func (s *stub) Create(_ context.Context, in layouts.Input) (*layouts.Layout, error) {
	s.gotInput = in
	return s.out, s.err
}
func (s *stub) Update(_ context.Context, id string, in layouts.Input) (*layouts.Layout, error) {
	s.gotID, s.gotInput = id, in
	return s.out, s.err
}
func (s *stub) Delete(_ context.Context, id string) error {
	s.gotID = id
	return s.err
}
func (s *stub) MakeDefault(_ context.Context, id string) (*layouts.Layout, error) {
	s.gotID = id
	return s.out, s.err
}
func (s *stub) Preview(_ context.Context, in layouts.Input) (*appdocuments.File, error) {
	s.gotInput = in
	if s.err != nil {
		return nil, s.err
	}
	return &appdocuments.File{Name: "factuur-2026-0001.pdf", Data: []byte("%PDF-p")}, nil
}

func serve(t *testing.T, s *stub, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	spec, err := genlayouts.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	genlayouts.RegisterHandlers(g, handler.NewHandler(s, s))
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

const input = `{"name":"Shop","style":"modern","accent_color":"#0F766E","font":"sans","logo_side":"left","address_side":"left","footer":"Thanks",
	"logo":{"content_type":"image/png","data":"iVBORw=="}}`

func sample() *layouts.Layout {
	return &layouts.Layout{ID: layoutID, Name: "Shop", Style: layouts.StyleModern, AccentColor: "#0f766e", Font: layouts.FontSans,
		LogoSide: layouts.Left, AddressSide: layouts.Left, Footer: "Thanks", IsDefault: true, CreatedAt: stamp, UpdatedAt: stamp}
}

func TestCreateLayout(t *testing.T) {
	s := &stub{out: sample()}

	w := serve(t, s, http.MethodPost, "/api/v1/document-layouts", input)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, layouts.Input{Name: "Shop", Style: layouts.StyleModern, AccentColor: "#0F766E", Font: layouts.FontSans, LogoSide: layouts.Left,
		AddressSide: layouts.Left, Footer: "Thanks", Logo: &layouts.Logo{ContentType: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}}}, s.gotInput)
	assert.JSONEq(t, `{"data":{"id":"`+layoutID+`","name":"Shop","style":"modern","accent_color":"#0f766e","font":"sans","logo_side":"left","address_side":"left",
		"footer":"Thanks","logo":null,"is_default":true,"created_at":"2026-11-27T09:00:00Z","updated_at":"2026-11-27T09:00:00Z"}}`, w.Body.String())
}

func TestCreateLayout_contractRefusesUnknownStyle(t *testing.T) {
	w := serve(t, &stub{}, http.MethodPost, "/api/v1/document-layouts", `{"name":"x","style":"fancy","accent_color":"#000000","font":"sans","logo_side":"left","address_side":"left"}`)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestListLayoutPresets(t *testing.T) {
	w := serve(t, &stub{}, http.MethodGet, "/api/v1/document-layouts/presets", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body genlayouts.LayoutPresetsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Len(t, *body.Data, 3)
}

func TestPreviewLayout(t *testing.T) {
	s := &stub{}

	w := serve(t, s, http.MethodPost, "/api/v1/document-layouts/preview", input)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "application/pdf", w.Header().Get("Content-Type"))
	assert.Equal(t, "%PDF-p", w.Body.String())
	assert.Equal(t, "Shop", s.gotInput.Name)
}

func TestLayout_errors(t *testing.T) {
	cases := map[string]struct {
		err          error
		method, path string
		body         string
		want         int
	}{
		"missing":        {layouts.ErrNotFound, http.MethodGet, "/api/v1/document-layouts/" + layoutID, "", http.StatusNotFound},
		"default in use": {layouts.ErrLastLayout, http.MethodDelete, "/api/v1/document-layouts/" + layoutID, "", http.StatusConflict},
		"logo too large": {layouts.ErrLogoTooLarge, http.MethodPut, "/api/v1/document-layouts/" + layoutID, input, http.StatusUnprocessableEntity},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := serve(t, &stub{err: tc.err}, tc.method, tc.path, tc.body)
			assert.Equal(t, tc.want, w.Code, w.Body.String())
		})
	}
}

func TestMakeDefaultAndDelete(t *testing.T) {
	s := &stub{out: sample()}

	w := serve(t, s, http.MethodPost, "/api/v1/document-layouts/"+layoutID+"/default", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, layoutID, s.gotID)

	w = serve(t, s, http.MethodDelete, "/api/v1/document-layouts/"+layoutID, "")
	assert.Equal(t, http.StatusNoContent, w.Code)
}
