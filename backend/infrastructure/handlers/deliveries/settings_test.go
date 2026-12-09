package deliveries_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/deliveries"
)

const catID = "3f6d1c2a-0b7e-4c1d-9a2f-5e8b7c6d4a31"

type stubGetSettings struct {
	out *deliveriesDomain.Settings
	err error
}

func (s *stubGetSettings) Execute(context.Context) (*deliveriesDomain.Settings, error) {
	return s.out, s.err
}

type stubUpdateSettings struct {
	got    appdeliveries.UpdateSettingsInput
	called bool
	err    error
}

func (s *stubUpdateSettings) Execute(_ context.Context, in appdeliveries.UpdateSettingsInput) (*deliveriesDomain.Settings, error) {
	s.got, s.called = in, true
	if s.err != nil {
		return nil, s.err
	}
	out := deliveriesDomain.NewSettings("t", in.OwnDeliveryMethods, in.ColdChainCategoryIDs)
	return &out, nil
}

func settingsRouter(t *testing.T, get *stubGetSettings, update *stubUpdateSettings) *handler.Handler {
	return handler.NewHandler(handler.UseCases{GetSettings: get, UpdateSettings: update})
}

func TestGetDeliverySettings(t *testing.T) {
	saved := deliveriesDomain.NewSettings("t", []string{"cb_frozen_delivery"}, []string{catID})
	r := newRouter(t, settingsRouter(t, &stubGetSettings{out: &saved}, &stubUpdateSettings{}))

	w := do(t, r, http.MethodGet, "/api/v1/deliveries/settings", "", true)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body gendeliveries.DeliverySettingsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, []string{"cb_frozen_delivery"}, body.Data.OwnDeliveryMethods)
	require.Len(t, body.Data.ColdChainCategoryIds, 1)
	assert.Equal(t, catID, body.Data.ColdChainCategoryIds[0].String())
}

func TestGetDeliverySettings_NeedsAToken(t *testing.T) {
	r := newRouter(t, settingsRouter(t, &stubGetSettings{}, &stubUpdateSettings{}))

	w := do(t, r, http.MethodGet, "/api/v1/deliveries/settings", "", false)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestUpdateDeliverySettings(t *testing.T) {
	update := &stubUpdateSettings{}
	r := newRouter(t, settingsRouter(t, &stubGetSettings{}, update))

	w := do(t, r, http.MethodPut, "/api/v1/deliveries/settings",
		fmt.Sprintf(`{"own_delivery_methods":["cb_frozen_delivery"],"cold_chain_category_ids":[%q]}`, catID), true)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, appdeliveries.UpdateSettingsInput{OwnDeliveryMethods: []string{"cb_frozen_delivery"}, ColdChainCategoryIDs: []string{catID}}, update.got)
}

func TestUpdateDeliverySettings_Forbidden(t *testing.T) {
	update := &stubUpdateSettings{err: fmt.Errorf("x: %w", deliveriesDomain.ErrSettingsForbidden)}
	r := newRouter(t, settingsRouter(t, &stubGetSettings{}, update))

	w := do(t, r, http.MethodPut, "/api/v1/deliveries/settings", `{"own_delivery_methods":[],"cold_chain_category_ids":[]}`, true)

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "DELIVERY_SETTINGS_FORBIDDEN")
}

func TestUpdateDeliverySettings_InvalidBodyIsRejected(t *testing.T) {
	update := &stubUpdateSettings{}
	r := newRouter(t, settingsRouter(t, &stubGetSettings{}, update))

	w := do(t, r, http.MethodPut, "/api/v1/deliveries/settings", `{"own_delivery_methods":["x"],"cold_chain_category_ids":["not-a-uuid"]}`, true)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.False(t, update.called)
}

func TestGetDeliverySettings_UnknownErrorIs500(t *testing.T) {
	r := newRouter(t, settingsRouter(t, &stubGetSettings{err: errors.New("db down")}, &stubUpdateSettings{}))

	w := do(t, r, http.MethodGet, "/api/v1/deliveries/settings", "", true)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
}
