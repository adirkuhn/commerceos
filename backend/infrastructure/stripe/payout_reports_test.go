package stripe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
)

const reportCSV = "automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,currency,gross,fee,net,reporting_category,description,payment_intent_id,charge_id,source_id\n" +
	"po_1,2026-11-04 00:00:00,txn_1,2026-11-01 10:00:00,eur,100.00,1.65,98.35,charge,Order 1,pi_1,ch_1,ch_1\n"

// fakeStripe answers the Reporting API as its reference documents it.
func fakeStripe(t *testing.T, status string) (*httptest.Server, *http.Request) {
	t.Helper()
	var created http.Request
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _, _ := r.BasicAuth()
		bearer := r.Header.Get("Authorization")
		if user != "rk_test_reports" && bearer != "Bearer rk_test_reports" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"type":"invalid_request_error","message":"Invalid API Key provided"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/reporting/report_types/"+PayoutReportType:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": PayoutReportType, "object": "reporting.report_type",
				"data_available_start": 1735689600, "data_available_end": 1764547200})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/reporting/report_runs":
			require.NoError(t, r.ParseForm())
			created = *r
			created.Form = r.Form
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "frr_1", "object": "reporting.report_run", "status": "pending"})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/reporting/report_runs/frr_1":
			run := map[string]any{"id": "frr_1", "object": "reporting.report_run", "status": status}
			if status == "succeeded" {
				run["result"] = map[string]any{"id": "file_1", "object": "file", "url": srv.URL + "/v1/files/file_1/contents"}
			}
			if status == "failed" {
				run["error"] = "Report failed"
			}
			_ = json.NewEncoder(w).Encode(run)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/files/file_1/contents":
			w.Header().Set("Content-Type", "text/csv")
			_, _ = w.Write([]byte(reportCSV))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &created
}

func TestPayoutReports(t *testing.T) {
	srv, created := fakeStripe(t, "succeeded")
	p := NewPayoutReports(Config{APIKey: "rk_test_reports", BaseURL: srv.URL, HTTPClient: srv.Client()})
	ctx := context.Background()

	until, err := p.AvailableUntil(ctx)
	require.NoError(t, err)
	assert.Equal(t, time.Unix(1764547200, 0).UTC(), until)

	from, to := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	id, err := p.Start(ctx, from, to)
	require.NoError(t, err)
	assert.Equal(t, "frr_1", id)
	assert.Equal(t, PayoutReportType, created.Form.Get("report_type"))
	assert.Equal(t, strconv.FormatInt(from.Unix(), 10), created.Form.Get("parameters[interval_start]"))
	assert.Equal(t, strconv.FormatInt(to.Unix(), 10), created.Form.Get("parameters[interval_end]"))
	assert.Equal(t, "charge_id", created.Form.Get("parameters[columns][11]"))

	r, err := p.Report(ctx, "frr_1")
	require.NoError(t, err)
	assert.Equal(t, banking.PayoutReportSucceeded, r.Status)
	assert.Equal(t, reportCSV, string(r.Data), "downloaded with the key")
}

func TestPayoutReports_pendingAndFailed(t *testing.T) {
	for status, want := range map[string]banking.PayoutReportStatus{"pending": banking.PayoutReportPending, "failed": banking.PayoutReportFailed} {
		srv, _ := fakeStripe(t, status)
		p := NewPayoutReports(Config{APIKey: "rk_test_reports", BaseURL: srv.URL, HTTPClient: srv.Client()})
		r, err := p.Report(context.Background(), "frr_1")
		require.NoError(t, err)
		assert.Equal(t, want, r.Status)
		assert.Empty(t, r.Data)
	}
}

func TestPayoutReports_aRefusedKeyIsTyped(t *testing.T) {
	srv, _ := fakeStripe(t, "succeeded")
	p := NewPayoutReports(Config{APIKey: "rk_wrong", BaseURL: srv.URL, HTTPClient: srv.Client()})
	_, err := p.AvailableUntil(context.Background())
	assert.ErrorIs(t, err, banking.ErrPayoutSyncKeyRejected)
	assert.NotContains(t, err.Error(), "rk_wrong", "never the key")
}
