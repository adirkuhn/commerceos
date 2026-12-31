package revolut

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/banking"
)

// PayoutReports reads a Revolut merchant account's payouts (#412): the
// payouts completed in a period, then the Merchant API's payout statement
// report of each, merged into one file the payout import reads
// (bankfile.RevolutPayoutStatements). One report covers one payout, so a
// run id is the list of payout:report-run pairs it asked for.
type PayoutReports struct {
	api merchantAPI
	now func() time.Time
}

func NewPayoutReports(cfg Config) *PayoutReports {
	return &PayoutReports{api: newMerchantAPI(cfg), now: time.Now}
}

// WithClock sets "now", for tests.
func (p *PayoutReports) WithClock(now func() time.Time) *PayoutReports {
	p.now = now
	return p
}

// statementColumns are asked for by name, so every file has the same
// columns; the merged file leads them with payout_id.
var statementColumns = []string{
	"created_date", "completed_date", "payout_affected_date", "affected_payout_amount", "transaction_id", "order_id", "type",
	"transaction_amount", "transaction_currency", "state", "original_transaction_id", "original_order_id", "fee_amount",
	"fee_currency", "settlement_amount", "settlement_currency", "payout_total_amount", "payout_date",
}

// noPayouts is the run id of a period without completed payouts.
const noPayouts = "none"

// AvailableUntil: Revolut reports on payouts up to now. A payout still
// processing is read once completed, within the sync's week of overlap.
func (p *PayoutReports) AvailableUntil(context.Context) (time.Time, error) {
	return p.now().UTC(), nil
}

type payout struct {
	ID        string    `json:"id"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
}

// Start asks for the payout statement of every payout completed in
// [from, to), oldest first.
func (p *PayoutReports) Start(ctx context.Context, from, to time.Time) (string, error) {
	q := url.Values{
		"from_created_date": {from.UTC().Format(time.RFC3339)},
		"to_created_date":   {to.UTC().Format(time.RFC3339)},
		"state":             {"completed"},
		"limit":             {"500"},
	}
	var payouts []payout
	if err := p.do(ctx, http.MethodGet, "/payouts?"+q.Encode(), nil, &payouts); err != nil {
		return "", fmt.Errorf("revolut: list payouts: %w", err)
	}
	sort.SliceStable(payouts, func(i, j int) bool { return payouts[i].CreatedAt.Before(payouts[j].CreatedAt) })
	var pairs []string
	for _, po := range payouts {
		var run struct {
			ID string `json:"report_run_id"`
		}
		body := map[string]any{"type": "payout_statement_report", "format": "csv",
			"filter": map[string]string{"payout_id": po.ID}, "options": map[string]any{"columns": statementColumns}}
		if err := p.do(ctx, http.MethodPost, "/report-runs", body, &run); err != nil {
			return "", fmt.Errorf("revolut: create payout statement: %w", err)
		}
		pairs = append(pairs, po.ID+":"+run.ID)
	}
	if len(pairs) == 0 {
		return noPayouts, nil
	}
	return strings.Join(pairs, ","), nil
}

// Report is pending until every statement is made, failed when one could
// not be (or its file expired: the next step asks again), else the merged
// statements.
func (p *PayoutReports) Report(ctx context.Context, runID string) (banking.PayoutReport, error) {
	header := append([]string{"payout_id"}, statementColumns...)
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	if err := w.Write(header); err != nil {
		return banking.PayoutReport{}, err
	}
	if runID == noPayouts {
		w.Flush()
		return banking.PayoutReport{Status: banking.PayoutReportSucceeded, Data: out.Bytes()}, w.Error()
	}
	pairs, err := splitRunID(runID)
	if err != nil {
		return banking.PayoutReport{}, err
	}
	for _, pr := range pairs {
		var run struct {
			Status string `json:"status"`
		}
		if err := p.do(ctx, http.MethodGet, "/report-runs/"+url.PathEscape(pr.run), nil, &run); err != nil {
			return banking.PayoutReport{}, fmt.Errorf("revolut: payout statement: %w", err)
		}
		switch run.Status {
		case "completed":
		case "processing":
			return banking.PayoutReport{Status: banking.PayoutReportPending}, nil
		default:
			return banking.PayoutReport{Status: banking.PayoutReportFailed, Error: "payout " + pr.payout + " statement " + run.Status}, nil
		}
	}
	for _, pr := range pairs {
		status, data, err := p.api.call(ctx, http.MethodGet, "/report-runs/"+url.PathEscape(pr.run)+"/file", nil)
		if err := refusal(status, data, err); err != nil {
			return banking.PayoutReport{}, fmt.Errorf("revolut: download payout statement: %w", err)
		}
		if err := appendStatement(w, pr.payout, data); err != nil {
			return banking.PayoutReport{}, fmt.Errorf("revolut: payout %s statement: %w", pr.payout, err)
		}
	}
	w.Flush()
	return banking.PayoutReport{Status: banking.PayoutReportSucceeded, Data: out.Bytes()}, w.Error()
}

type runPair struct{ payout, run string }

func splitRunID(runID string) ([]runPair, error) {
	var out []runPair
	for _, part := range strings.Split(runID, ",") {
		po, run, ok := strings.Cut(part, ":")
		if !ok || po == "" || run == "" {
			return nil, fmt.Errorf("revolut: unknown payout report run %q", runID)
		}
		out = append(out, runPair{po, run})
	}
	return out, nil
}

// appendStatement writes one payout's statement rows in statementColumns
// order, led by its payout id, whatever order the file has them in.
func appendStatement(w *csv.Writer, payoutID string, data []byte) error {
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))).ReadAll()
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	at := map[string]int{}
	for i, h := range rows[0] {
		at[strings.TrimSpace(h)] = i
	}
	for _, row := range rows[1:] {
		rec := make([]string, 0, len(statementColumns)+1)
		rec = append(rec, payoutID)
		for _, c := range statementColumns {
			v := ""
			if i, ok := at[c]; ok && i < len(row) {
				v = row[i]
			}
			rec = append(rec, v)
		}
		if err := w.Write(rec); err != nil {
			return err
		}
	}
	return nil
}

func (p *PayoutReports) do(ctx context.Context, method, path string, body, out any) error {
	status, data, err := p.api.call(ctx, method, path, body)
	if err := refusal(status, data, err); err != nil {
		return err
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

// refusal types Revolut's refusal of the key; the message never holds it.
func refusal(status int, data []byte, err error) error {
	switch {
	case err != nil:
		return err
	case status == http.StatusUnauthorized:
		return banking.ErrPayoutSyncKeyRejected
	case status == http.StatusForbidden:
		return banking.ErrPayoutSyncPermission
	case status < 200 || status >= 300:
		return errors.New("status " + fmt.Sprint(status) + ": " + truncate(data, 300))
	}
	return nil
}
