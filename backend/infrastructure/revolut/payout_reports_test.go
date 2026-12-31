package revolut

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
)

// statementCSV is a payout_statement_report file as the Merchant API's
// OpenAPI document describes it (the columns asked for), made up.
func statementCSV(payoutTx, sale string, cents string) string {
	return strings.Join(statementColumns, ",") + "\n" +
		"2026-12-01T10:00:00Z,2026-12-01T10:00:05Z,2026-12-02T06:00:00Z,true," + sale + ",ord-" + sale + ",Settlement,10.00,EUR,COMPLETED,,,0.15,EUR," + cents + ",EUR," + cents + ",2026-12-02T06:00:00Z\n" +
		"2026-12-02T06:00:00Z,2026-12-02T06:00:01Z,2026-12-02T06:00:00Z,true," + payoutTx + ",,Payout,-" + cents + ",EUR,COMPLETED,,,0.00,EUR,-" + cents + ",EUR," + cents + ",2026-12-02T06:00:00Z\n"
}

// fakeReports answers the Merchant API's payout and report-run operations.
type fakeReports struct {
	t        *testing.T
	status   int
	listed   http.Header
	query    map[string][]string
	runs     map[string]string // report run id -> status
	files    map[string]string // report run id -> CSV
	requests []map[string]any
}

func (f *fakeReports) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	assert.Equal(f.t, "Bearer sk_revolut", r.Header.Get("Authorization"))
	assert.Equal(f.t, merchantAPIVersion, r.Header.Get("Revolut-Api-Version"))
	if f.status != 0 {
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(`{"code":"forbidden","timestamp":1}`))
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/payouts":
		f.query = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": "po-2", "state": "completed", "created_at": "2026-12-03T06:00:00Z", "destination_type": "current_pocket", "amount": 985, "currency": "EUR"},
			{"id": "po-1", "state": "completed", "created_at": "2026-12-02T06:00:00Z", "destination_type": "current_pocket", "amount": 3420, "currency": "EUR"},
		})
	case r.Method == http.MethodPost && r.URL.Path == "/api/report-runs":
		var body map[string]any
		require.NoError(f.t, json.NewDecoder(r.Body).Decode(&body))
		f.requests = append(f.requests, body)
		id := "run-" + body["filter"].(map[string]any)["payout_id"].(string)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"report_run_id": id, "status": "processing"})
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/file"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/report-runs/"), "/file")
		w.Header().Set("Content-Type", "text/csv")
		_, _ = w.Write([]byte(f.files[id]))
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/report-runs/"):
		id := strings.TrimPrefix(r.URL.Path, "/api/report-runs/")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"report_run_id": id, "status": f.runs[id]})
	default:
		f.t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

func reportsAgainst(t *testing.T, f *fakeReports) *PayoutReports {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return NewPayoutReports(Config{APIKey: "sk_revolut", BaseURL: srv.URL + "/api"})
}

var (
	from = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to   = time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
)

func TestPayoutReports_StartAsksForAStatementPerCompletedPayout(t *testing.T) {
	f := &fakeReports{t: t}

	runID, err := reportsAgainst(t, f).Start(context.Background(), from, to)

	require.NoError(t, err)
	assert.Equal(t, []string{"2026-12-01T00:00:00Z"}, f.query["from_created_date"])
	assert.Equal(t, []string{"2026-12-08T00:00:00Z"}, f.query["to_created_date"])
	assert.Equal(t, []string{"completed"}, f.query["state"])
	require.Len(t, f.requests, 2)
	assert.Equal(t, "payout_statement_report", f.requests[0]["type"])
	assert.Equal(t, "csv", f.requests[0]["format"])
	assert.Equal(t, map[string]any{"payout_id": "po-1"}, f.requests[0]["filter"], "oldest first")
	assert.Equal(t, "po-1:run-po-1,po-2:run-po-2", runID)
}

func TestPayoutReports_NoPayoutsIsAnEmptyReport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	src := NewPayoutReports(Config{APIKey: "sk_revolut", BaseURL: srv.URL + "/api"})

	runID, err := src.Start(context.Background(), from, to)
	require.NoError(t, err)
	rep, err := src.Report(context.Background(), runID)
	require.NoError(t, err)
	assert.Equal(t, banking.PayoutReportSucceeded, rep.Status)
	payouts, _, err := bankfile.ParsePayouts(rep.Data)
	require.NoError(t, err)
	assert.Empty(t, payouts)
}

func TestPayoutReports_ReportWaitsForEveryRunThenMergesThem(t *testing.T) {
	f := &fakeReports{t: t,
		runs:  map[string]string{"run-po-1": "completed", "run-po-2": "processing"},
		files: map[string]string{"run-po-1": statementCSV("tx-payout-1", "tx-1", "9.85"), "run-po-2": statementCSV("tx-payout-2", "tx-2", "4.85")},
	}
	src := reportsAgainst(t, f)

	rep, err := src.Report(context.Background(), "po-1:run-po-1,po-2:run-po-2")
	require.NoError(t, err)
	assert.Equal(t, banking.PayoutReportPending, rep.Status)

	f.runs["run-po-2"] = "completed"
	rep, err = src.Report(context.Background(), "po-1:run-po-1,po-2:run-po-2")
	require.NoError(t, err)
	require.Equal(t, banking.PayoutReportSucceeded, rep.Status)
	payouts, format, err := bankfile.ParsePayouts(rep.Data)
	require.NoError(t, err)
	assert.Equal(t, bankfile.RevolutPayoutStatements, format)
	require.Len(t, payouts, 2)
	assert.Equal(t, "tx-payout-1", payouts[0].ID)
	assert.False(t, payouts[0].Incomplete)
	assert.Equal(t, "tx-payout-2", payouts[1].ID)
}

func TestPayoutReports_AFailedOrExpiredRunFailsTheReport(t *testing.T) {
	for _, status := range []string{"failed", "expired"} {
		f := &fakeReports{t: t, runs: map[string]string{"run-po-1": status}}
		rep, err := reportsAgainst(t, f).Report(context.Background(), "po-1:run-po-1")
		require.NoError(t, err)
		assert.Equal(t, banking.PayoutReportFailed, rep.Status, status)
		assert.Contains(t, rep.Error, status)
	}
}

func TestPayoutReports_RefusalsAreTyped(t *testing.T) {
	cases := map[int]error{http.StatusUnauthorized: banking.ErrPayoutSyncKeyRejected, http.StatusForbidden: banking.ErrPayoutSyncPermission}
	for status, want := range cases {
		_, err := reportsAgainst(t, &fakeReports{t: t, status: status}).Start(context.Background(), from, to)
		require.ErrorIs(t, err, want)
		assert.NotContains(t, err.Error(), "sk_revolut")
	}
	_, err := reportsAgainst(t, &fakeReports{t: t}).Report(context.Background(), "garbage")
	require.Error(t, err, "a run id it did not make")
}

func TestPayoutReports_AvailableUntilIsNow(t *testing.T) {
	now := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	src := NewPayoutReports(Config{APIKey: "k"}).WithClock(func() time.Time { return now })
	until, err := src.AvailableUntil(context.Background())
	require.NoError(t, err)
	assert.Equal(t, now, until)
}
