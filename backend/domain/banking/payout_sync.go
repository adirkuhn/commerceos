package banking

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Reading a payment provider's payout reports automatically (#329): a
// provider account is linked to the shop's connection to that provider,
// and its payout reports are fetched daily from SyncFrom on and read as an
// uploaded report is (ImportPayouts), so a payout is never added twice.

var (
	ErrPayoutSyncNotFound    = errs.New("PAYOUT_SYNC_NOT_FOUND", "this account does not read its payout reports automatically")
	ErrPayoutSyncNotProvider = errs.New("PAYOUT_SYNC_NOT_PROVIDER", "only a payment provider account reads payout reports")
	// ErrPayoutSyncProvider: the connection is to another provider than the
	// account's, or reports from it are not read automatically yet.
	ErrPayoutSyncProvider    = errs.New("PAYOUT_SYNC_PROVIDER", "this connection cannot read this account's payout reports")
	ErrPayoutSyncFrom        = errs.New("PAYOUT_SYNC_INVALID_FROM", "pick the day to read payouts from: not in the future")
	ErrPayoutSyncKeyRejected = errs.New("PAYOUT_SYNC_KEY_REJECTED", "the provider refused the connection's key")
	ErrPayoutSyncPermission  = errs.New("PAYOUT_SYNC_PERMISSION", "the connection's key may not read reports: give it read access to reports and files")
	ErrPayoutSyncReport      = errs.New("PAYOUT_SYNC_REPORT_FAILED", "the provider could not make the payout report")
	ErrPayoutSyncFailed      = errs.New("PAYOUT_SYNC_FAILED", "the payout report could not be read")
)

const (
	// payoutSyncEvery is how often reports are fetched once caught up.
	payoutSyncEvery = 23 * time.Hour
	// payoutWindow caps one report, so a long backfill goes in parts.
	payoutWindow = 31 * 24 * time.Hour
	// payoutOverlap reads again the days before the last report: a payout
	// settled late is caught, and one read before is not added twice.
	payoutOverlap      = 7 * 24 * time.Hour
	payoutFirstBackoff = time.Hour
	payoutMaxBackoff   = 24 * time.Hour
)

// PayoutSync is a provider account's automatic payout report reading.
type PayoutSync struct {
	ID           string
	TenantID     string
	AccountID    string
	ConnectionID string
	// SyncFrom is the first day read (the backfill the shop picked).
	SyncFrom time.Time
	// SyncedTo is the end of the last report read; nil before the first.
	SyncedTo *time.Time
	// Behind: the last report stopped at payoutWindow, there is more.
	Behind bool
	// PendingRunID is a report the provider is still making, for
	// PendingFrom..PendingTo.
	PendingRunID           string
	PendingFrom, PendingTo time.Time
	LastSyncedAt           *time.Time
	LastErrorCode          string
	Failures               int
	NextAttemptAt          *time.Time
	CreatedAt, UpdatedAt   time.Time
}

// Due says whether the job should look at it now: a report being made is
// asked for; after a failure it waits its backoff; caught up, once a day.
func (s PayoutSync) Due(now time.Time) bool {
	if s.NextAttemptAt != nil && now.Before(*s.NextAttemptAt) {
		return false
	}
	if s.PendingRunID != "" || s.Behind || s.LastSyncedAt == nil || s.LastErrorCode != "" {
		return true
	}
	return !now.Before(s.LastSyncedAt.Add(payoutSyncEvery))
}

// Window is the next report's period: from a week before the last report's
// end (SyncFrom at first) to what the provider has data for, at most
// payoutWindow; ok false when there is nothing new.
func (s PayoutSync) Window(availableEnd time.Time) (from, to time.Time, ok bool) {
	from = s.SyncFrom
	if s.SyncedTo != nil {
		if back := s.SyncedTo.Add(-payoutOverlap); back.After(from) {
			from = back
		}
		if !availableEnd.After(*s.SyncedTo) {
			return from, *s.SyncedTo, false
		}
	}
	to = availableEnd
	if to.Sub(from) > payoutWindow {
		to = from.Add(payoutWindow)
	}
	return from, to, to.After(from)
}

// Started records a report asked for.
func (s *PayoutSync) Started(runID string, from, to time.Time) {
	s.PendingRunID, s.PendingFrom, s.PendingTo = runID, from, to
}

// Finished records the pending report read. A report cut at a month
// leaves the sync behind: the next part is asked for at once.
func (s *PayoutSync) Finished(now time.Time) {
	to := s.PendingTo
	s.SyncedTo, s.Behind = &to, s.PendingTo.Sub(s.PendingFrom) >= payoutWindow
	s.PendingRunID, s.PendingFrom, s.PendingTo = "", time.Time{}, time.Time{}
	s.succeeded(now)
}

// UpToDate records a look that found nothing new.
func (s *PayoutSync) UpToDate(now time.Time) {
	s.Behind = false
	s.succeeded(now)
}

func (s *PayoutSync) succeeded(now time.Time) {
	s.LastSyncedAt, s.LastErrorCode, s.Failures, s.NextAttemptAt = &now, "", 0, nil
}

// Failed records a failure with its code and backs off: an hour, doubling
// to a day. A report being made is dropped and asked for again.
func (s *PayoutSync) Failed(now time.Time, code string) {
	s.PendingRunID, s.PendingFrom, s.PendingTo = "", time.Time{}, time.Time{}
	s.Failures++
	wait := payoutFirstBackoff << (s.Failures - 1)
	if wait > payoutMaxBackoff || wait <= 0 {
		wait = payoutMaxBackoff
	}
	next := now.Add(wait)
	s.LastErrorCode, s.NextAttemptAt = code, &next
}

// PayoutReportStatus is how far the provider is with a report.
type PayoutReportStatus string

const (
	PayoutReportPending   PayoutReportStatus = "pending"
	PayoutReportSucceeded PayoutReportStatus = "succeeded"
	PayoutReportFailed    PayoutReportStatus = "failed"
)

// PayoutReport is a report run: its file once it succeeded.
type PayoutReport struct {
	Status PayoutReportStatus
	Data   []byte
	Error  string
}

// PayoutReportSource makes and fetches one connection's payout reports.
// Errors: ErrPayoutSyncKeyRejected, ErrPayoutSyncPermission, else any.
type PayoutReportSource interface {
	// AvailableUntil is the end of the data the provider can report on.
	AvailableUntil(ctx context.Context) (time.Time, error)
	Start(ctx context.Context, from, to time.Time) (runID string, err error)
	Report(ctx context.Context, runID string) (PayoutReport, error)
}

// PayoutSyncRepository stores the syncs (tenant scoped; ListAll under
// bypass_rls for the job).
type PayoutSyncRepository interface {
	GetPayoutSync(ctx context.Context, accountID string) (*PayoutSync, error)
	SavePayoutSync(ctx context.Context, s *PayoutSync) error
	DeletePayoutSync(ctx context.Context, accountID string) error
	ListPayoutSyncs(ctx context.Context) ([]PayoutSync, error)
}
