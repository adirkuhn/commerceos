// Package assets holds a shop's fixed assets: things it bought to use for
// years (a van, a till, shelving) whose cost is written off over their
// useful life instead of at once.
//
// Depreciation is straight-line and monthly: the cost less the residual
// value, spread evenly over the useful life in months, each month rounded
// to the cent and the last month taking what rounding left over. What an
// asset is worth (its book value) and how much is written off so far are
// worked out from its schedule, never stored.
package assets

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrNotFound          = errs.New("ASSET_NOT_FOUND", "fixed asset not found")
	ErrNameRequired      = errs.New("ASSET_NAME_REQUIRED", "give the asset a name")
	ErrCostNotPositive   = errs.New("ASSET_COST_NOT_POSITIVE", "an asset's cost is more than zero")
	ErrResidualInvalid   = errs.New("ASSET_RESIDUAL_INVALID", "the residual value is at least zero and at most the cost")
	ErrLifeInvalid       = errs.New("ASSET_LIFE_INVALID", "the useful life is between 1 and 1200 months")
	ErrStartBeforeBuy    = errs.New("ASSET_START_BEFORE_PURCHASE", "depreciation starts in or after the month the asset was bought")
	ErrAccountsMissing   = errs.New("ASSET_ACCOUNTS_MISSING", "pick the asset's ledger accounts, or set up the fixed asset accounts first")
	ErrAccountsSame      = errs.New("ASSET_ACCOUNTS_SAME", "the asset, depreciation and expense accounts are three different accounts")
	ErrAccountUnknown    = errs.New("ASSET_ACCOUNT_UNKNOWN", "the account picked for the asset is not in the chart")
	ErrDisposed          = errs.New("ASSET_DISPOSED", "the asset is disposed of; undo that first")
	ErrNotDisposed       = errs.New("ASSET_NOT_DISPOSED", "the asset is not disposed of")
	ErrDisposalDate      = errs.New("ASSET_DISPOSAL_DATE", "an asset is disposed of on or after the day it was bought")
	ErrProceedsInvalid   = errs.New("ASSET_PROCEEDS_INVALID", "the proceeds are zero or more")
	ErrProceedsAccount   = errs.New("ASSET_PROCEEDS_ACCOUNT", "pick the account the proceeds were booked on")
	ErrLineNotUsable     = errs.New("ASSET_LINE_NOT_USABLE", "only a line of a booked purchase invoice or receipt becomes an asset")
	ErrLineAlreadyAsset  = errs.New("ASSET_LINE_ALREADY_ASSET", "this line is already an asset")
	ErrFromLineImmutable = errs.New("ASSET_FROM_LINE_FIXED", "the purchase line an asset was made from cannot change")
)

// MaxLifeMonths is a hundred years.
const MaxLifeMonths = 1200

// FromLine is the purchase line an asset was made from: the line at
// Position of a booked incoming document. Its cost moves from the line's
// expense account to the asset account.
type FromLine struct {
	DocumentID string
	Position   int
}

// Asset is one fixed asset of a shop.
type Asset struct {
	ID          string
	TenantID    string
	Name        string
	Description string
	// AssetAccountID holds the asset's cost on the balance sheet.
	AssetAccountID string
	// DepreciationAccountID holds what is written off so far (accumulated
	// depreciation), against the cost.
	DepreciationAccountID string
	// ExpenseAccountID takes each month's depreciation as a cost.
	ExpenseAccountID string
	PurchaseDate     time.Time
	Cost             int64
	Residual         int64
	LifeMonths       int
	// StartMonth is the first month written off (its first day).
	StartMonth time.Time
	// ProrateFirstMonth writes off only the days the asset was had in the
	// month it was bought, when that is StartMonth; what that leaves goes
	// in one month more at the end. Off: each month is a whole one.
	ProrateFirstMonth bool
	From              *FromLine
	// DisposedOn is the day the asset was sold or scrapped; nil while the
	// shop has it.
	DisposedOn *time.Time
	// Proceeds is what it was sold for, booked on ProceedsAccountID.
	Proceeds          int64
	ProceedsAccountID *string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// MonthOf is the first day of t's month.
func MonthOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// MonthEnd is the last day of the month m is in.
func MonthEnd(m time.Time) time.Time { return MonthOf(m).AddDate(0, 1, -1) }

func day(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }

// Normalize trims the text and truncates the dates to days and the start
// to its month.
func (a *Asset) Normalize() {
	a.Name, a.Description = strings.TrimSpace(a.Name), strings.TrimSpace(a.Description)
	a.PurchaseDate, a.StartMonth = day(a.PurchaseDate), MonthOf(a.StartMonth)
	if a.DisposedOn != nil {
		d := day(*a.DisposedOn)
		a.DisposedOn = &d
	}
}

// Validate checks what an asset needs to be written off.
func (a Asset) Validate() error {
	switch {
	case a.Name == "":
		return ErrNameRequired
	case a.Cost <= 0:
		return ErrCostNotPositive
	case a.Residual < 0 || a.Residual > a.Cost:
		return ErrResidualInvalid
	case a.LifeMonths < 1 || a.LifeMonths > MaxLifeMonths:
		return ErrLifeInvalid
	case a.StartMonth.Before(MonthOf(a.PurchaseDate)):
		return ErrStartBeforeBuy
	case a.AssetAccountID == "" || a.DepreciationAccountID == "" || a.ExpenseAccountID == "":
		return ErrAccountsMissing
	case a.AssetAccountID == a.DepreciationAccountID || a.AssetAccountID == a.ExpenseAccountID || a.DepreciationAccountID == a.ExpenseAccountID:
		return ErrAccountsSame
	}
	return nil
}

// Month is one month of an asset's schedule.
type Month struct {
	// Month is the month's first day; it posts on its last.
	Month  time.Time
	Amount int64
}

// End is the day the month's depreciation is posted on.
func (m Month) End() time.Time { return MonthEnd(m.Month) }

// Schedule is every month of the useful life with what it writes off:
// (cost - residual) / life rounded half up, the last month taking the
// rest so the months add up to exactly cost - residual. A prorated first
// month (partFirst) writes off its share of days, rounded half up, and
// the life gets one month more for the rest.
func (a Asset) Schedule() []Month {
	if a.LifeMonths < 1 {
		return nil
	}
	total := a.Cost - a.Residual
	n := int64(a.LifeMonths)
	each := (2*total + n) / (2 * n)
	months := a.LifeMonths
	first, part := a.partFirst(each)
	if part {
		months++
	}
	out := make([]Month, months)
	var sum int64
	for i := range out {
		amount := each
		switch {
		case i == len(out)-1:
			amount = total - sum
		case i == 0 && part:
			amount = first
		}
		out[i] = Month{Month: a.StartMonth.AddDate(0, i, 0), Amount: amount}
		sum += amount
	}
	return out
}

// partFirst is what a prorated first month writes off: each for the days
// from the purchase to the month's end; ok is false when the first month
// is a whole one.
func (a Asset) partFirst(each int64) (int64, bool) {
	if !a.ProrateFirstMonth || a.PurchaseDate.Day() == 1 || !MonthOf(a.PurchaseDate).Equal(MonthOf(a.StartMonth)) {
		return 0, false
	}
	days := int64(MonthEnd(a.PurchaseDate).Day())
	had := days - int64(a.PurchaseDate.Day()) + 1
	return (2*each*had + days) / (2 * days), true
}

// Written reports whether month m is written off by day asOf: its last
// day has come, and the asset was not disposed of before it.
func (a Asset) Written(m Month, asOf time.Time) bool {
	end := m.End()
	if end.After(day(asOf)) {
		return false
	}
	return a.DisposedOn == nil || !end.After(*a.DisposedOn)
}

// MonthAt is the schedule's month starting on month; ok is false when the
// useful life does not cover it.
func (a Asset) MonthAt(month time.Time) (Month, bool) {
	month = MonthOf(month)
	for _, m := range a.Schedule() {
		if m.Month.Equal(month) {
			return m, true
		}
	}
	return Month{}, false
}

// Due are the months written off by asOf.
func (a Asset) Due(asOf time.Time) []Month {
	var out []Month
	for _, m := range a.Schedule() {
		if a.Written(m, asOf) {
			out = append(out, m)
		}
	}
	return out
}

// Accumulated is what is written off by asOf.
func (a Asset) Accumulated(asOf time.Time) int64 {
	var sum int64
	for _, m := range a.Due(asOf) {
		sum += m.Amount
	}
	return sum
}

// BookValue is what the asset is worth on asOf: its cost less what is
// written off, or nothing once it is disposed of.
func (a Asset) BookValue(asOf time.Time) int64 {
	if a.DisposedOn != nil && !a.DisposedOn.After(day(asOf)) {
		return 0
	}
	if day(asOf).Before(a.PurchaseDate) {
		return 0
	}
	return a.Cost - a.Accumulated(asOf)
}

// Disposal is how disposing of an asset posts.
type Disposal struct {
	On time.Time
	// Accumulated is what was written off up to the disposal.
	Accumulated int64
	Proceeds    int64
	// Result is the gain (above zero) or loss (below zero): proceeds less
	// the book value at disposal.
	Result int64
}

// Disposal is how the asset's disposal posts; ok is false while the shop
// still has it.
func (a Asset) Disposal() (Disposal, bool) {
	if a.DisposedOn == nil {
		return Disposal{}, false
	}
	acc := a.Accumulated(*a.DisposedOn)
	return Disposal{On: *a.DisposedOn, Accumulated: acc, Proceeds: a.Proceeds, Result: a.Proceeds - (a.Cost - acc)}, true
}

// Dispose records the asset as sold or scrapped on on, for proceeds
// booked on account (nil when there are none).
func (a *Asset) Dispose(on time.Time, proceeds int64, account *string, now time.Time) error {
	if a.DisposedOn != nil {
		return ErrDisposed
	}
	on = day(on)
	switch {
	case on.Before(a.PurchaseDate):
		return ErrDisposalDate
	case proceeds < 0:
		return ErrProceedsInvalid
	case proceeds > 0 && (account == nil || *account == ""):
		return ErrProceedsAccount
	}
	if proceeds == 0 {
		account = nil
	}
	a.DisposedOn, a.Proceeds, a.ProceedsAccountID, a.UpdatedAt = &on, proceeds, account, now
	return nil
}

// UndoDisposal gives the asset back to the shop.
func (a *Asset) UndoDisposal(now time.Time) error {
	if a.DisposedOn == nil {
		return ErrNotDisposed
	}
	a.DisposedOn, a.Proceeds, a.ProceedsAccountID, a.UpdatedAt = nil, 0, nil, now
	return nil
}

// Filter narrows a list of assets.
type Filter struct {
	// Disposed: nil lists all, true only those disposed of, false those
	// the shop has.
	Disposed *bool
}

// Repository stores a shop's assets, scoped to the tenant in ctx by RLS.
// Every call runs in the caller's tenant transaction.
type Repository interface {
	Create(ctx context.Context, a *Asset) error
	Update(ctx context.Context, a *Asset) error
	// Delete removes an asset from the shop's list; its postings are
	// reversed by the books.
	Delete(ctx context.Context, id string) error
	Get(ctx context.Context, id string) (*Asset, error)
	List(ctx context.Context, f Filter) ([]Asset, error)
	// ByLine is the asset made from a purchase line, nil when none.
	ByLine(ctx context.Context, line FromLine) (*Asset, error)
}
