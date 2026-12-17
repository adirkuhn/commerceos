// Package finoverview is the money part of the Today page: cash, what
// customers owe and what is owed to suppliers, the VAT to file, the
// result so far this year, and what needs attention in the books. Each
// figure comes from the same use case as its report, so the page and the
// report never disagree.
package finoverview

//events:none -- the overview only reads; the VAT periods it may lay out are laid out by application/periods, which records nothing for that either

import (
	"context"
	"fmt"
	"log"
	"time"

	"gorm.io/gorm"

	appassets "github.com/adirkuhn/commerceos/application/assets"
	appposting "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/application/shopday"
	appstatements "github.com/adirkuhn/commerceos/application/statements"
	appstockbooks "github.com/adirkuhn/commerceos/application/stockbooks"
	appvat "github.com/adirkuhn/commerceos/application/vatreturn"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ErrAdminOnly: the overview shows the shop's money, for owners and
// admins only.
var ErrAdminOnly = errs.New("FINANCIAL_OVERVIEW_ADMIN_ONLY", "only owners and admins see the financial overview")

// Reports is application/statements.
type Reports interface {
	CashFlow(ctx context.Context, r statements.Range) (statements.CashFlow, error)
	Ageing(ctx context.Context, side appstatements.Side, date time.Time) (statements.Ageing, error)
	ProfitAndLoss(ctx context.Context, ranges []statements.Range) (statements.ProfitAndLoss, error)
}

// VAT is application/vatreturn.
type VAT interface {
	Due(ctx context.Context, today time.Time) (*appvat.DueReturn, error)
	DueOSS(ctx context.Context, today time.Time) (*appvat.DueOSSQuarter, error)
}

// Bank is application/banking.
type Bank interface {
	ListAccounts(ctx context.Context) ([]banking.Summary, error)
	ListTransactions(ctx context.Context, f banking.Filter) ([]banking.Transaction, int, error)
}

// Posting is application/posting.
type Posting interface {
	Status(ctx context.Context) (appposting.Status, error)
}

// StockBooks is application/stockbooks.
type StockBooks interface {
	Get(ctx context.Context) (appstockbooks.Settings, error)
}

// Assets is application/assets.
type Assets interface {
	Accounts(ctx context.Context) (appassets.Accounts, error)
}

// Counts counts what has no use case of its own to ask; it runs in the
// caller's tenant transaction.
type Counts interface {
	// Years are the shop's financial years, for the year to date.
	Years(ctx context.Context) ([]periods.Year, error)
	// DraftIncoming is how many purchase invoices and receipts wait to be
	// booked.
	DraftIncoming(ctx context.Context) (int, error)
	// FixedAssets is how many fixed assets the shop keeps (deleted ones
	// left out).
	FixedAssets(ctx context.Context) (int, error)
	// RulePaymentFailed is how many invoices an order rule issued but
	// could not record their order's payment on (#121).
	RulePaymentFailed(ctx context.Context) (int, error)
}

// Deps are what the service needs.
type Deps struct {
	DB       *gorm.DB
	Settings shopday.Settings
	Reports  Reports
	VAT      VAT
	Bank     Bank
	Posting  Posting
	Stock    StockBooks
	Assets   Assets
	Counts   Counts
	Now      func() time.Time
}

type Service struct{ d Deps }

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}
}

// Section names a part of the overview, as Unavailable lists them.
type Section string

const (
	SectionCash        Section = "cash"
	SectionReceivables Section = "receivables"
	SectionPayables    Section = "payables"
	SectionVAT         Section = "vat"
	SectionOSS         Section = "oss"
	SectionProfit      Section = "profit"
	SectionAttention   Section = "attention"
)

// CashAccount is one cash or bank ledger account with its balance; the
// financial account fields are set when one is booked on it.
type CashAccount struct {
	LedgerAccountID    string
	FinancialAccountID string
	Name               string
	Kind               banking.Kind
	BalanceMinor       int64
	LastImportAt       *time.Time
}

// Cash is the money in the cash and bank accounts on today.
type Cash struct {
	Accounts   []CashAccount
	TotalMinor int64
}

// Open is what is open on one side (customers or suppliers) on today.
type Open struct {
	TotalMinor   int64
	OverdueMinor int64
	Documents    int
	Overdue      int
}

// Profit is the result so far this year next to the same days last year.
type Profit struct {
	Range, Compare                statements.Range
	RevenueMinor, ResultMinor     int64
	CompareRevenue, CompareResult int64
}

// MissingRole names a part of the books that is switched on but lacks
// ledger accounts.
type MissingRole string

const (
	MissingStock  MissingRole = "stock"
	MissingAssets MissingRole = "fixed_assets"
)

// Attention is what needs doing in the books.
type Attention struct {
	PostingProblems  int
	OpenTransactions int
	DraftDocuments   int
	// RulePaymentFailed: invoices an order rule issued but could not
	// record their order's payment on; they ask to be paid until the shop
	// records it.
	RulePaymentFailed int
	MissingRoles      []MissingRole
}

// Overview is the money part of the Today page. Ledger is false until the
// chart of accounts is set up; the ledger figures (cash, receivables and
// payables, VAT, profit) are then nil. A part that could not be worked
// out is nil and listed in Unavailable, so the rest still shows.
type Overview struct {
	Today       time.Time
	Currency    string
	Ledger      bool
	Cash        *Cash
	Receivables *Open
	Payables    *Open
	VAT         *appvat.DueReturn
	OSS         *appvat.DueOSSQuarter
	Profit      *Profit
	Attention   *Attention
	Unavailable []Section
}

// Get is the overview for the caller's shop, for owners and admins.
func (s *Service) Get(ctx context.Context) (Overview, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return Overview{}, ErrAdminOnly
	}
	var out Overview
	var drafts, assetCount, unsettled int
	var years []periods.Year
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		st, err := s.d.Settings.Get(ctx)
		if err != nil {
			return err
		}
		if st == nil {
			st = &settings.TenantSettings{}
		}
		out.Today, out.Currency = st.Today(s.d.Now()), st.DefaultCurrency
		if drafts, err = s.d.Counts.DraftIncoming(ctx); err != nil {
			return err
		}
		if assetCount, err = s.d.Counts.FixedAssets(ctx); err != nil {
			return err
		}
		if unsettled, err = s.d.Counts.RulePaymentFailed(ctx); err != nil {
			return err
		}
		years, err = s.d.Counts.Years(ctx)
		return err
	})
	if err != nil {
		return out, fmt.Errorf("financialOverview: %w", err)
	}
	status, err := s.d.Posting.Status(ctx)
	if err != nil {
		return out, fmt.Errorf("financialOverview: %w", err)
	}
	out.Ledger = status.Ledger

	s.part(&out, SectionAttention, func() error {
		a, err := s.attention(ctx, status, drafts, assetCount)
		if a != nil {
			a.RulePaymentFailed = unsettled
		}
		out.Attention = a
		return err
	})
	if !out.Ledger {
		return out, nil
	}
	s.part(&out, SectionCash, func() (err error) { out.Cash, err = s.cash(ctx, out.Today); return })
	s.part(&out, SectionReceivables, func() (err error) {
		out.Receivables, err = s.open(ctx, appstatements.Debtors, out.Today)
		return
	})
	s.part(&out, SectionPayables, func() (err error) {
		out.Payables, err = s.open(ctx, appstatements.Creditors, out.Today)
		return
	})
	s.part(&out, SectionVAT, func() (err error) { out.VAT, err = s.d.VAT.Due(ctx, out.Today); return })
	s.part(&out, SectionOSS, func() (err error) { out.OSS, err = s.d.VAT.DueOSS(ctx, out.Today); return })
	s.part(&out, SectionProfit, func() (err error) { out.Profit, err = s.profit(ctx, out.Today, years); return })
	return out, nil
}

// part works out one section; a failure leaves it out, logged, instead of
// failing the whole page.
func (s *Service) part(out *Overview, name Section, fn func() error) {
	if err := fn(); err != nil {
		log.Printf("financialOverview %s: %v", name, err)
		out.Unavailable = append(out.Unavailable, name)
	}
}

func (s *Service) attention(ctx context.Context, status appposting.Status, drafts, assetCount int) (*Attention, error) {
	a := &Attention{PostingProblems: status.Problems, DraftDocuments: drafts, MissingRoles: []MissingRole{}}
	_, open, err := s.d.Bank.ListTransactions(ctx, banking.Filter{State: "open", Page: 1, PerPage: 1})
	if err != nil {
		return nil, err
	}
	a.OpenTransactions = open
	if !status.Ledger {
		return a, nil
	}
	stock, err := s.d.Stock.Get(ctx)
	if err != nil {
		return nil, err
	}
	if stock.From != nil && missing(ledger.StockRoles(), func(r ledger.Role) string { return stock.Accounts[r].ID }) {
		a.MissingRoles = append(a.MissingRoles, MissingStock)
	}
	if assetCount > 0 {
		acc, err := s.d.Assets.Accounts(ctx)
		if err != nil {
			return nil, err
		}
		if !acc.Complete() {
			a.MissingRoles = append(a.MissingRoles, MissingAssets)
		}
	}
	return a, nil
}

func missing(roles []ledger.Role, id func(ledger.Role) string) bool {
	for _, r := range roles {
		if id(r) == "" {
			return true
		}
	}
	return false
}

func (s *Service) cash(ctx context.Context, today time.Time) (*Cash, error) {
	flow, err := s.d.Reports.CashFlow(ctx, statements.Range{From: today, To: today})
	if err != nil {
		return nil, err
	}
	fin, err := s.d.Bank.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	byLedger := map[string]banking.Summary{}
	for _, f := range fin {
		if f.LedgerAccountID != nil {
			byLedger[*f.LedgerAccountID] = f
		}
	}
	out := &Cash{Accounts: []CashAccount{}, TotalMinor: flow.Total.Closing}
	for _, a := range flow.Accounts {
		row := CashAccount{LedgerAccountID: a.AccountID, Name: a.Name, BalanceMinor: a.Closing}
		if f, ok := byLedger[a.AccountID]; ok {
			row.FinancialAccountID, row.Name, row.Kind, row.LastImportAt = f.ID, f.Name, f.Kind, f.LastImportAt
		}
		out.Accounts = append(out.Accounts, row)
	}
	return out, nil
}

func (s *Service) open(ctx context.Context, side appstatements.Side, today time.Time) (*Open, error) {
	a, err := s.d.Reports.Ageing(ctx, side, today)
	if err != nil {
		return nil, err
	}
	out := &Open{TotalMinor: a.Total}
	for _, p := range a.Parties {
		for _, it := range p.Items {
			out.Documents++
			if it.DueDate != nil && it.DueDate.Before(today) {
				out.Overdue++
				out.OverdueMinor += it.Open
			}
		}
	}
	return out, nil
}

// YearToDate is the first day of today's financial year (the first of
// January when no year holds today) through today, next to the same days
// a year earlier (29 February compares with 28 February).
func YearToDate(today time.Time, years []periods.Year) (statements.Range, statements.Range) {
	this := statements.Range{From: time.Date(today.Year(), 1, 1, 0, 0, 0, 0, time.UTC), To: today}
	if y := periods.YearOf(years, today); y != nil {
		this.From = y.Start
	}
	to := time.Date(today.Year()-1, today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	if to.Month() != today.Month() {
		to = to.AddDate(0, 0, -to.Day())
	}
	return this, statements.Range{From: this.From.AddDate(-1, 0, 0), To: to}
}

func (s *Service) profit(ctx context.Context, today time.Time, years []periods.Year) (*Profit, error) {
	this, last := YearToDate(today, years)
	pl, err := s.d.Reports.ProfitAndLoss(ctx, []statements.Range{this, last})
	if err != nil {
		return nil, err
	}
	out := &Profit{Range: this, Compare: last}
	if len(pl.Result) == 2 {
		out.ResultMinor, out.CompareResult = pl.Result[0], pl.Result[1]
	}
	for _, sec := range pl.Sections {
		if sec.Type != ledger.Revenue || len(sec.Totals) != 2 {
			continue
		}
		out.RevenueMinor += sec.Totals[0]
		out.CompareRevenue += sec.Totals[1]
	}
	return out, nil
}
