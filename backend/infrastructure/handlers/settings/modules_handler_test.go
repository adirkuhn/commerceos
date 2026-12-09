package settings_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
)

type stubListModules struct{ err error }

func (s *stubListModules) Execute(context.Context) ([]settingsDomain.ModuleState, error) {
	if s.err != nil {
		return nil, s.err
	}
	return settingsDomain.NewModuleSet(nil).List(), nil
}

// stubUpdateModule runs the real domain rules, so the 404/422 cases use
// the actual error values.
type stubUpdateModule struct {
	err    error
	module string
	on     bool
}

func (s *stubUpdateModule) Execute(_ context.Context, module string, enabled bool) ([]settingsDomain.ModuleState, error) {
	s.module, s.on = module, enabled
	if s.err != nil {
		return nil, s.err
	}
	id, err := settingsDomain.ParseModule(module)
	if err != nil {
		return nil, fmt.Errorf("updateModule: %w", err)
	}
	set := settingsDomain.NewModuleSet(nil)
	if err := set.Change(id, enabled); err != nil {
		return nil, fmt.Errorf("updateModule: %w", err)
	}
	return set.List(), nil
}

type moduleEnvelope struct {
	Data []struct {
		ID       string   `json:"id"`
		Enabled  bool     `json:"enabled"`
		Requires []string `json:"requires"`
		NeededBy []string `json:"needed_by"`
	} `json:"data"`
	Error *struct {
		Code string `json:"code"`
	} `json:"error"`
}

func decodeModules(t *testing.T, raw []byte) moduleEnvelope {
	t.Helper()
	var body moduleEnvelope
	require.NoError(t, json.Unmarshal(raw, &body))
	return body
}

func TestListModulesHandler(t *testing.T) {
	r := newTestRouter(newTestHandler(&stubGetTenantSettings{}, &stubUpdateTenantSettings{}))

	w := doRequest(r, http.MethodGet, "/api/v1/settings/modules", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	body := decodeModules(t, w.Body.Bytes())
	require.Len(t, body.Data, len(settingsDomain.Modules()))
	assert.Equal(t, "contacts", body.Data[0].ID)
	assert.Equal(t, []string{}, body.Data[0].Requires, "requires is always a list")
	assert.Equal(t, []string{"sales", "invoices", "buying"}, body.Data[0].NeededBy)
	for _, m := range body.Data {
		if m.ID == "buying" {
			assert.Equal(t, []string{"warehouse", "contacts"}, m.Requires)
			assert.Equal(t, []string{}, m.NeededBy)
		}
	}
}

func TestListModulesHandler_internalErrorIsNotLeaked(t *testing.T) {
	r := newTestRouter(newTestHandler(&stubGetTenantSettings{}, &stubUpdateTenantSettings{}, &stubListModules{err: errSecretDB}))

	w := doRequest(r, http.MethodGet, "/api/v1/settings/modules", nil)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "secret")
}

func TestUpdateModuleHandler(t *testing.T) {
	update := &stubUpdateModule{}
	r := newTestRouter(newTestHandler(&stubGetTenantSettings{}, &stubUpdateTenantSettings{}, update))

	w := doRequest(r, http.MethodPut, "/api/v1/settings/modules/marketing", map[string]any{"enabled": false})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "marketing", update.module)
	assert.False(t, update.on)
	for _, m := range decodeModules(t, w.Body.Bytes()).Data {
		if m.ID == "marketing" {
			assert.False(t, m.Enabled)
		}
	}
}

func TestUpdateModuleHandler_errors(t *testing.T) {
	cases := []struct {
		path   string
		body   any
		status int
		code   string
	}{
		{"/api/v1/settings/modules/nope", map[string]any{"enabled": true}, http.StatusNotFound, "MODULE_UNKNOWN"},
		{"/api/v1/settings/modules/sales", map[string]any{"enabled": false}, http.StatusUnprocessableEntity, "MODULE_IN_USE"},
		{"/api/v1/settings/modules/warehouse", map[string]any{"enabled": false}, http.StatusUnprocessableEntity, "MODULE_IN_USE"},
		{"/api/v1/settings/modules/marketing", "not json", http.StatusBadRequest, "INVALID_REQUEST"},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			r := newTestRouter(newTestHandler(&stubGetTenantSettings{}, &stubUpdateTenantSettings{}))

			w := doRequest(r, http.MethodPut, tc.path, tc.body)

			require.Equal(t, tc.status, w.Code, w.Body.String())
			body := decodeModules(t, w.Body.Bytes())
			require.NotNil(t, body.Error)
			assert.Equal(t, tc.code, body.Error.Code)
		})
	}
}
