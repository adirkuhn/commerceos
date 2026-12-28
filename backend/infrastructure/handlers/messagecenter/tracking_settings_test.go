package messagecenter_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
)

type stubTracking struct {
	s   mcDomain.TrackingSettings
	err error
}

func (s *stubTracking) Get(context.Context) (mcDomain.TrackingSettings, error) { return s.s, s.err }
func (s *stubTracking) Update(_ context.Context, in mcDomain.TrackingSettings) (mcDomain.TrackingSettings, error) {
	if s.err != nil {
		return mcDomain.TrackingSettings{}, s.err
	}
	s.s = in
	return in, nil
}

// #343: whether WooCommerce orders get the parcel messages.
func TestTrackingSettingsHandler(t *testing.T) {
	s := &stubTracking{}
	r := newTestRouter(sentHandler(nil, nil, nil).WithTrackingSettings(s))

	w := doRequest(r, http.MethodGet, "/api/v1/tracking-settings", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"woocommerce":false}`, dataOf(t, w.Body.Bytes()))

	w = doRequest(r, http.MethodPut, "/api/v1/tracking-settings", `{"woocommerce":true}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"woocommerce":true}`, dataOf(t, w.Body.Bytes()))
	assert.True(t, s.s.WooCommerce)

	w = doRequest(r, http.MethodPut, "/api/v1/tracking-settings", `{}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, "leaving it out never switches it off")

	s.err = errors.New("db down")
	w = doRequest(r, http.MethodGet, "/api/v1/tracking-settings", "")
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}
