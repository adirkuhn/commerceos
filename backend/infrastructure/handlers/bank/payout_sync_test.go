package bank_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/integrations"
	bankhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/bank"
	"github.com/adirkuhn/commerceos/infrastructure/revolut"
)

// #329: the payout sync routes.

type fakeSyncs struct {
	got     *banking.PayoutSync
	err     error
	linked  [3]any
	removed string
	ran     string
}

func (f *fakeSyncs) Get(context.Context, string) (*banking.PayoutSync, error) { return f.got, f.err }
func (f *fakeSyncs) Link(_ context.Context, id, conn string, from time.Time) (*banking.PayoutSync, error) {
	f.linked = [3]any{id, conn, from}
	return f.got, f.err
}
func (f *fakeSyncs) Unlink(_ context.Context, id string) error { f.removed = id; return f.err }
func (f *fakeSyncs) SyncNow(_ context.Context, id string) (*banking.PayoutSync, error) {
	f.ran = id
	return f.got, f.err
}

func syncRouter(f *fakeSyncs) *gin.Engine {
	r := gin.New()
	genbank.RegisterHandlers(r.Group("/api/v1"), bankhandler.NewHandler(&fakeSvc{}).WithPayoutSyncs(f))
	return r
}

func TestPayoutSyncRoutes(t *testing.T) {
	synced := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	f := &fakeSyncs{got: &banking.PayoutSync{AccountID: "fa-1", ConnectionID: "conn-1", SyncFrom: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		SyncedTo: &synced, PendingRunID: "frr_1", LastErrorCode: "PAYOUT_SYNC_PERMISSION", Failures: 1}}
	r := syncRouter(f)

	w := do(t, r, http.MethodPut, "/api/v1/bank-accounts/fa-1/payout-sync", `{"connection_id":"conn-1","sync_from":"2026-11-01"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, [3]any{"fa-1", "conn-1", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)}, f.linked)
	var res genbank.PayoutSyncResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
	assert.True(t, res.Data.Pending)
	assert.Equal(t, "2026-11-01", res.Data.SyncFrom.String())
	assert.Equal(t, "PAYOUT_SYNC_PERMISSION", *res.Data.LastErrorCode)
	assert.NotContains(t, w.Body.String(), "frr_1", "the provider's run id stays inside")

	assert.Equal(t, http.StatusOK, do(t, r, http.MethodGet, "/api/v1/bank-accounts/fa-1/payout-sync", "").Code)
	assert.Equal(t, http.StatusOK, do(t, r, http.MethodPost, "/api/v1/bank-accounts/fa-1/payout-sync/run", "").Code)
	assert.Equal(t, "fa-1", f.ran)
	assert.Equal(t, http.StatusNoContent, do(t, r, http.MethodDelete, "/api/v1/bank-accounts/fa-1/payout-sync", "").Code)
	assert.Equal(t, "fa-1", f.removed)
}

func TestPayoutSyncRoutes_errors(t *testing.T) {
	cases := map[string]struct {
		err    error
		method string
		path   string
		body   string
		want   int
	}{
		"no sync":            {banking.ErrPayoutSyncNotFound, http.MethodGet, "", "", http.StatusNotFound},
		"unknown connection": {integrations.ErrConnectionNotFound, http.MethodPut, "", `{"connection_id":"x","sync_from":"2026-11-01"}`, http.StatusNotFound},
		"unknown account":    {banking.ErrNotFound, http.MethodPut, "", `{"connection_id":"x","sync_from":"2026-11-01"}`, http.StatusNotFound},
		"another provider":   {banking.ErrPayoutSyncProvider, http.MethodPut, "", `{"connection_id":"x","sync_from":"2026-11-01"}`, http.StatusUnprocessableEntity},
		"missing fields":     {nil, http.MethodPut, "", `{}`, http.StatusUnprocessableEntity},
		"bad date":           {nil, http.MethodPut, "", `{"connection_id":"x","sync_from":"soon"}`, http.StatusUnprocessableEntity},
		"run without sync":   {banking.ErrPayoutSyncNotFound, http.MethodPost, "/run", "", http.StatusNotFound},
		"unlink without":     {banking.ErrPayoutSyncNotFound, http.MethodDelete, "", "", http.StatusNotFound},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := syncRouter(&fakeSyncs{err: tc.err})
			w := do(t, r, tc.method, "/api/v1/bank-accounts/fa-1/payout-sync"+tc.path, tc.body)
			assert.Equal(t, tc.want, w.Code, w.Body.String())
		})
	}
}

// #412: Stripe and Revolut connections read payout reports; no other.
func TestPayoutSources_ByProvider(t *testing.T) {
	src, err := bankhandler.PayoutSources{}.NewPayoutReportSource(integrations.ProviderRevolut, "k")
	require.NoError(t, err)
	assert.IsType(t, &revolut.PayoutReports{}, src)
	_, err = bankhandler.PayoutSources{}.NewPayoutReportSource(integrations.ProviderStripe, "k")
	require.NoError(t, err)
	_, err = bankhandler.PayoutSources{}.NewPayoutReportSource(integrations.ProviderWooCommerce, "k")
	assert.ErrorIs(t, err, banking.ErrPayoutSyncProvider)
}
