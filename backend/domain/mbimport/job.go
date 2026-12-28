package mbimport

import (
	"context"
	"errors"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrNotFound              = errs.New("MONEYBIRD_IMPORT_NOT_FOUND", "there is no import from Moneybird")
	ErrRunning               = errs.New("MONEYBIRD_IMPORT_RUNNING", "an import from Moneybird is already under way")
	ErrTokenRequired         = errs.New("MONEYBIRD_IMPORT_TOKEN_REQUIRED", "paste a Moneybird API token")
	ErrTokenRejected         = errs.New("MONEYBIRD_IMPORT_TOKEN_REJECTED", "Moneybird did not accept the API token")
	ErrUnknownAdministration = errs.New("MONEYBIRD_IMPORT_UNKNOWN_ADMINISTRATION", "the token cannot read this Moneybird administration")
	ErrOwnerOnly             = errs.New("MONEYBIRD_IMPORT_OWNER_ONLY", "only the shop's owner can import from Moneybird")
	ErrNotResumable          = errs.New("MONEYBIRD_IMPORT_NOT_RESUMABLE", "only a stopped or failed import can be resumed")
	ErrNotCancellable        = errs.New("MONEYBIRD_IMPORT_NOT_CANCELLABLE", "only an import under way can be cancelled")
	// ErrNotInMoneybird reports a record or file Moneybird does not have
	// (any more).
	ErrNotInMoneybird = errors.New("moneybird has no such record")
)

// Step kinds, in the order an import runs them: accounts and VAT codes
// first, as every document refers to them. A contact becomes a customer
// when an invoice names it and a supplier when a purchase does; the
// contacts step then takes in the ones no document named, as customers.
const (
	StepLedgerAccounts = "ledger_accounts"
	StepTaxRates       = "tax_rates"
	StepContacts       = "contacts"
	StepSalesInvoices  = "sales_invoices"
	// StepExternalSalesInvoices takes in the sales invoiced elsewhere (a
	// till, a webshop) that Moneybird booked.
	StepExternalSalesInvoices = "external_sales_invoices"
	StepPurchaseInvoices      = "purchase_invoices"
	StepReceipts              = "receipts"
	StepFinancialAccounts     = "financial_accounts"
	StepFinancialMutations    = "financial_mutations"
	StepAssets                = "assets"
	// StepJournalDocuments takes in the entries booked by hand in
	// Moneybird (general journal documents): after the accounts and
	// contacts they book on.
	StepJournalDocuments = "journal_documents"
	// StepOriginals takes in the sales invoices' PDFs, last: one request
	// each, so the books are in long before.
	StepOriginals = "originals"
)

// Steps is every step in order.
var Steps = []string{StepLedgerAccounts, StepTaxRates, StepSalesInvoices, StepExternalSalesInvoices, StepPurchaseInvoices, StepReceipts,
	StepContacts, StepFinancialAccounts, StepFinancialMutations, StepAssets, StepJournalDocuments, StepOriginals}

// State is where an import is.
type State string

const (
	// Queued waits for the scheduler, at NextRunAt.
	Queued State = "queued"
	// Running is being worked on.
	Running   State = "running"
	Done      State = "done"
	Failed    State = "failed"
	Cancelled State = "cancelled"
)

// Active is true while the import may still run.
func (s State) Active() bool { return s == Queued || s == Running }

// StaleAfter is how long after its last save a running import counts as
// left behind by a scheduler that stopped, and is taken up again.
const StaleAfter = 15 * time.Minute

// maxFailures is how often an import may fail in a row (Moneybird down,
// rate limit refused) before it stops; it can be resumed.
const maxFailures = 8

// StepProgress counts one step: records found, taken in (imported or
// already here) and refused.
type StepProgress struct {
	Kind   string
	Total  int
	Done   int
	Failed int
}

// Job is a shop's import of one Moneybird administration. The API token
// is kept, sealed, only while the import may run: finishing, failing for
// good or cancelling forgets it.
type Job struct {
	ID                 string
	TenantID           string
	AdministrationID   string
	AdministrationName string
	State              State
	// Step is the index in Steps of the step under way.
	Step        int
	Progress    []StepProgress
	Failures    int
	NextRunAt   time.Time
	LastError   string
	SealedToken []byte
	CreatedAt   time.Time
	UpdatedAt   time.Time
	FinishedAt  *time.Time
}

// NewJob queues an import to run right away.
func NewJob(tenantID string, admin Administration, sealed []byte, now time.Time) *Job {
	j := &Job{TenantID: tenantID, AdministrationID: admin.ID, AdministrationName: admin.Name, State: Queued,
		SealedToken: sealed, NextRunAt: now, CreatedAt: now, UpdatedAt: now}
	for _, k := range Steps {
		j.Progress = append(j.Progress, StepProgress{Kind: k})
	}
	return j
}

// Current is the step under way; nil once every step is through.
func (j *Job) Current() *StepProgress {
	if j.Step < 0 || j.Step >= len(j.Progress) {
		return nil
	}
	return &j.Progress[j.Step]
}

// Start marks the job taken by the scheduler.
func (j *Job) Start(now time.Time) {
	j.State, j.UpdatedAt = Running, now
}

// Next finishes the step under way; after the last one the import is done
// and the token forgotten.
func (j *Job) Next(now time.Time) {
	j.Step++
	j.Failures, j.LastError, j.UpdatedAt = 0, "", now
	// The job's own steps: one started before a step was added keeps its
	// list.
	if j.Step >= len(j.Progress) {
		j.finish(Done, now)
	}
}

// Pause gives the scheduler back a job whose step is not through yet, to
// go on with at its next run.
func (j *Job) Pause(now time.Time) {
	j.State, j.NextRunAt, j.UpdatedAt = Queued, now, now
}

// Fail records a run that failed as a whole. The job is tried again later,
// each time waiting longer, and stops after maxFailures in a row.
func (j *Job) Fail(reason string, now time.Time) {
	j.Failures++
	j.LastError, j.UpdatedAt = reason, now
	if j.Failures >= maxFailures {
		j.finish(Failed, now)
		return
	}
	j.State, j.NextRunAt = Queued, now.Add(Backoff(j.Failures))
}

// Stop ends the job at once, for a reason no retry fixes (the token was
// refused).
func (j *Job) Stop(reason string, now time.Time) {
	j.LastError = reason
	j.finish(Failed, now)
}

// Cancel stops an import under way.
func (j *Job) Cancel(now time.Time) error {
	if !j.State.Active() {
		return ErrNotCancellable
	}
	j.finish(Cancelled, now)
	return nil
}

// Resume goes on with a stopped or failed import where it was, with a
// token given again (the old one was forgotten).
func (j *Job) Resume(sealed []byte, now time.Time) error {
	if j.State != Failed && j.State != Cancelled {
		return ErrNotResumable
	}
	j.State, j.SealedToken, j.Failures, j.LastError, j.FinishedAt = Queued, sealed, 0, "", nil
	j.NextRunAt, j.UpdatedAt = now, now
	return nil
}

func (j *Job) finish(s State, now time.Time) {
	j.State, j.SealedToken, j.UpdatedAt = s, nil, now
	j.FinishedAt = &now
}

// Backoff is the wait after the n-th failure in a row: 1, 2, 4 ... minutes,
// at most 30.
func Backoff(n int) time.Duration {
	d := time.Minute
	for i := 1; i < n && d < 30*time.Minute; i++ {
		d *= 2
	}
	return min(d, 30*time.Minute)
}

// Problem is a record that could not be taken in, or came in with a note.
type Problem struct {
	Step     string
	SourceID ID
	Message  string
	At       time.Time
	// Note: something the import set up (a VAT code it added), not
	// something that failed to come in. Notes do not count as problems.
	Note bool
}

// Link ties a Moneybird record to what it became here, so an import run
// again skips it.
type Link struct {
	Kind     string
	SourceID ID
	TargetID string
	// Merged is true when a contact was taken in as a customer or
	// supplier already here rather than a new one.
	Merged bool
}

// Store keeps the shop's import, its links and problems, scoped to the
// tenant in ctx by RLS.
type Store interface {
	// Latest is the shop's most recent import; ErrNotFound when none.
	Latest(ctx context.Context) (*Job, error)
	Create(ctx context.Context, j *Job) error
	// Save writes the job and its progress.
	Save(ctx context.Context, j *Job) error
	// Due lists every shop's queued imports due at now, and running ones
	// not saved for StaleAfter (RLS bypassed).
	Due(ctx context.Context, now time.Time) ([]Job, error)
	// Claim marks a due import running at now, unless another scheduler
	// took it first (claimed false).
	Claim(ctx context.Context, id string, now time.Time) (claimed bool, err error)
	Target(ctx context.Context, administrationID, kind string, source ID) (string, bool, error)
	// Links lists the administration's links of a kind.
	Links(ctx context.Context, administrationID, kind string) ([]Link, error)
	SaveLink(ctx context.Context, administrationID string, l Link) error
	AddProblem(ctx context.Context, jobID string, p Problem) error
	Problems(ctx context.Context, jobID string, limit int) ([]Problem, int, error)
	// AddReview holds a contact for review; one already held is kept as
	// it is.
	AddReview(ctx context.Context, administrationID string, r Review) error
	// Review is a held contact; ErrNotFound when none.
	Review(ctx context.Context, administrationID, kind string, source ID) (*Review, error)
	SaveReview(ctx context.Context, administrationID string, r Review) error
	// PendingReviews are the contacts still waiting, oldest first, and
	// how many there are.
	PendingReviews(ctx context.Context, administrationID string, limit int) ([]Review, int, error)
	// Summary counts the administration's contacts merged, added and
	// waiting.
	Summary(ctx context.Context, administrationID string) (Summary, error)
	// StoredToken is the shop's saved API token, sealed; nil when none.
	StoredToken(ctx context.Context) (*SavedToken, error)
	SaveToken(ctx context.Context, t SavedToken) error
	DeleteToken(ctx context.Context) error
}

// SavedToken is a shop's Moneybird API token kept, sealed, in its
// settings, so imports start and resume without it pasted again.
type SavedToken struct {
	Sealed []byte
	SetAt  time.Time
}
