// Package ledger holds a shop's chart of accounts: the ledger accounts its
// bookkeeping posts to, started from a standard scheme or empty.
package ledger

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrUnknownScheme  = errs.New("CHART_UNKNOWN_SCHEME", "unknown chart of accounts")
	ErrUnknownSection = errs.New("CHART_UNKNOWN_SECTION", "unknown section of the chart of accounts")
	ErrAlreadySetUp   = errs.New("CHART_ALREADY_SET_UP", "the chart of accounts is already set up")
	ErrNotSetUp       = errs.New("CHART_NOT_SET_UP", "set up the chart of accounts first")
	// ErrNotRevenue: a line's category must be one of the shop's revenue
	// accounts.
	ErrNotRevenue = errs.New("LINE_CATEGORY_NOT_REVENUE", "a line's category is one of the shop's revenue accounts")
)

// Type groups accounts on the balance sheet and the profit and loss
// statement.
type Type string

const (
	FixedAssets         Type = "fixed_assets"
	CurrentAssets       Type = "current_assets"
	LiquidAssets        Type = "liquid_assets"
	Equity              Type = "equity"
	Provisions          Type = "provisions"
	LongTermLiabilities Type = "long_term_liabilities"
	CurrentLiabilities  Type = "current_liabilities"
	Revenue             Type = "revenue"
	CostOfSales         Type = "cost_of_sales"
	Expenses            Type = "expenses"
	FinancialIncome     Type = "financial"
	Taxes               Type = "taxes"
)

var types = []Type{FixedAssets, CurrentAssets, LiquidAssets, Equity, Provisions, LongTermLiabilities,
	CurrentLiabilities, Revenue, CostOfSales, Expenses, FinancialIncome, Taxes}

// ProfitAndLossTypes are the types on the profit and loss account; the
// others are on the balance sheet.
var ProfitAndLossTypes = []Type{Revenue, CostOfSales, Expenses, FinancialIncome, Taxes}

// ProfitAndLoss reports whether accounts of type t are on the profit and
// loss account: they start each financial year at zero.
func (t Type) ProfitAndLoss() bool {
	for _, x := range ProfitAndLossTypes {
		if x == t {
			return true
		}
	}
	return false
}

func (t Type) Valid() bool {
	for _, x := range types {
		if x == t {
			return true
		}
	}
	return false
}

// Role marks an account the books rely on, such as debtors. Every chart
// has one account per role.
type Role string

const (
	RoleDebtors    Role = "debtors"
	RoleCreditors  Role = "creditors"
	RoleVATPayable Role = "vat_payable"
	RoleInputVAT   Role = "input_vat"
	RoleBank       Role = "bank"
	RoleCash       Role = "cash"
	RoleSales      Role = "sales"
	RoleResult     Role = "result"
	RoleSuspense   Role = "suspense"
	// RoleExchangeResult takes the gain or loss when a document in another
	// currency is paid at another exchange rate than it was booked at.
	RoleExchangeResult Role = "exchange_result"
	// RolePaymentFees takes the fees a payment provider keeps from its
	// payouts.
	RolePaymentFees Role = "payment_fees"
)

// Account is one ledger account of a shop.
type Account struct {
	ID       string
	TenantID string
	// Code is the account number shown on reports.
	Code string
	Name string
	Type Type
	// Taxonomy is the account's code in the chart scheme, if any.
	Taxonomy string
	// Role is set on the accounts the books rely on.
	Role     Role
	Position int
	// ArchivedAt is set once the account is archived: kept for its
	// history and reports, no longer offered for new bookings.
	ArchivedAt *time.Time
}

// Archived reports whether the account is archived.
func (a Account) Archived() bool { return a.ArchivedAt != nil }

// Setup records how a shop's chart was started.
type Setup struct {
	TenantID string
	// Scheme is the chart scheme id, or "" for an empty chart.
	Scheme  string
	SetUpAt time.Time
	// Held: nothing is posted yet, until the shop has checked which
	// account each use books to and started bookkeeping. A chart the
	// shop sets up itself starts held; older and imported ones do not.
	Held bool
}

// Repository stores a shop's accounts, scoped to the tenant in ctx by RLS.
type Repository interface {
	List(ctx context.Context) ([]Account, error)
	CreateAll(ctx context.Context, accounts []Account) error
}

// SetupRepository stores how a shop's chart was started.
type SetupRepository interface {
	// Get returns nil when the chart is not set up yet.
	Get(ctx context.Context) (*Setup, error)
	Save(ctx context.Context, s Setup) error
}
