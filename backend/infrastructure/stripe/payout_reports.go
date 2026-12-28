package stripe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/stripe/stripe-go/v82"

	"github.com/adirkuhn/commerceos/domain/banking"
)

// Payout reports through Stripe's Reporting API (#329): a report run of
// the itemized payout reconciliation report, read once it succeeded as an
// uploaded report is (bankfile's Stripe payout format).

// PayoutReportType is the report: one row per balance transaction, with
// the automatic payout that settled it.
const PayoutReportType = "payout_reconciliation.itemized.5"

// payoutReportColumns are the columns bankfile.ParsePayouts reads.
var payoutReportColumns = []string{
	"automatic_payout_id", "automatic_payout_effective_at", "balance_transaction_id", "created", "currency",
	"gross", "fee", "net", "reporting_category", "description", "payment_intent_id", "charge_id", "source_id",
}

// maxReportSize bounds a downloaded report (the import's own limit is
// lower; this only stops a runaway download).
const maxReportSize = 64 << 20

// PayoutReports is one connection's report source.
type PayoutReports struct {
	key    string
	sc     *stripe.Client
	client *http.Client
}

var _ banking.PayoutReportSource = (*PayoutReports)(nil)

// NewPayoutReports makes the source for a secret or restricted key.
func NewPayoutReports(cfg Config) *PayoutReports {
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	return &PayoutReports{key: cfg.APIKey, sc: NewClient(cfg).sc, client: hc}
}

func (p *PayoutReports) AvailableUntil(ctx context.Context) (time.Time, error) {
	rt, err := p.sc.V1ReportingReportTypes.Retrieve(ctx, PayoutReportType, nil)
	if err != nil {
		return time.Time{}, reportErr("report type", err)
	}
	return time.Unix(rt.DataAvailableEnd, 0).UTC(), nil
}

func (p *PayoutReports) Start(ctx context.Context, from, to time.Time) (string, error) {
	cols := make([]*string, len(payoutReportColumns))
	for i := range payoutReportColumns {
		cols[i] = stripe.String(payoutReportColumns[i])
	}
	run, err := p.sc.V1ReportingReportRuns.Create(ctx, &stripe.ReportingReportRunCreateParams{
		ReportType: stripe.String(PayoutReportType),
		Parameters: &stripe.ReportingReportRunCreateParametersParams{
			IntervalStart: stripe.Int64(from.Unix()), IntervalEnd: stripe.Int64(to.Unix()), Columns: cols,
			Timezone: stripe.String("Etc/UTC"),
		},
	})
	if err != nil {
		return "", reportErr("create report run", err)
	}
	return run.ID, nil
}

func (p *PayoutReports) Report(ctx context.Context, runID string) (banking.PayoutReport, error) {
	run, err := p.sc.V1ReportingReportRuns.Retrieve(ctx, runID, nil)
	if err != nil {
		return banking.PayoutReport{}, reportErr("retrieve report run", err)
	}
	switch run.Status {
	case stripe.ReportingReportRunStatusSucceeded:
		if run.Result == nil || run.Result.URL == "" {
			return banking.PayoutReport{}, errors.New("stripe: report run succeeded without a file")
		}
		data, err := p.download(ctx, run.Result.URL)
		if err != nil {
			return banking.PayoutReport{}, err
		}
		return banking.PayoutReport{Status: banking.PayoutReportSucceeded, Data: data}, nil
	case stripe.ReportingReportRunStatusFailed:
		return banking.PayoutReport{Status: banking.PayoutReportFailed, Error: run.Error}, nil
	}
	return banking.PayoutReport{Status: banking.PayoutReportPending}, nil
}

// download reads the report's file, authenticated with the key as Stripe
// asks (basic auth, the key as user).
func (p *PayoutReports) download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("stripe: report file: %w", err)
	}
	req.SetBasicAuth(p.key, "")
	res, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("stripe: report file: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return nil, fmt.Errorf("stripe: report file: %w", banking.ErrPayoutSyncKeyRejected)
	case res.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("stripe: report file: %w", banking.ErrPayoutSyncPermission)
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("stripe: report file: status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxReportSize))
	if err != nil {
		return nil, fmt.Errorf("stripe: report file: %w", err)
	}
	return data, nil
}

// reportErr makes Stripe's refusal of the key a typed error; the message
// never holds the key.
func reportErr(step string, err error) error {
	var se *stripe.Error
	if errors.As(err, &se) {
		switch se.HTTPStatusCode {
		case http.StatusUnauthorized:
			return fmt.Errorf("stripe: %s: %w", step, banking.ErrPayoutSyncKeyRejected)
		case http.StatusForbidden:
			return fmt.Errorf("stripe: %s: %w", step, banking.ErrPayoutSyncPermission)
		}
		return fmt.Errorf("stripe: %s: %s %s", step, se.Code, se.Msg)
	}
	return fmt.Errorf("stripe: %s: %w", step, err)
}

// NewPayoutReportSource implements the banking app's factory for a Stripe
// connection's key.
func (ClientFactory) NewPayoutReportSource(apiKey string) banking.PayoutReportSource {
	return NewPayoutReports(Config{APIKey: apiKey})
}
