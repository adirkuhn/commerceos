// Package statements runs the bookkeeping reports: the balance sheet,
// the profit and loss account, the ageing of debtors and creditors, and
// a financial year's audit file.
package statements

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/auditfile"
	"github.com/adirkuhn/commerceos/domain/chartscheme"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ErrYearNotFound: no financial year has that id.
var ErrYearNotFound = periods.ErrYearNotFound

var (
	ErrRangeInvalid = statements.ErrRangeOrder
	ErrUnknownSide  = errs.New("AGEING_UNKNOWN_SIDE", "ageing is of debtors or creditors")
)

// Side is whose open documents an ageing lists.
type Side string

const (
	Debtors   Side = "debtors"
	Creditors Side = "creditors"
)

// Journal reads the balances and entries the reports are made of
// (repositories.JournalRepo).
type Journal interface {
	TrialBalance(ctx context.Context, from, to, yearStart *time.Time) ([]journal.Balance, error)
	Movements(ctx context.Context, from, to time.Time) ([]journal.Balance, error)
	// BalancesOn and MovementsIn read every column of a statement in
	// one pass: a column per date, or per span.
	BalancesOn(ctx context.Context, dates []time.Time) ([][]journal.Balance, error)
	// ResultsByYear is the result per financial year up to each date,
	// for the result not closed yet per year.
	ResultsByYear(ctx context.Context, dates []time.Time) ([]journal.YearResult, error)
	MovementsIn(ctx context.Context, spans []journal.Span) ([][]journal.Balance, error)
	Between(ctx context.Context, from, to time.Time) ([]journal.Entry, error)
}

type Chart interface {
	List(ctx context.Context) ([]ledger.Account, error)
}

type ChartSetup interface {
	Get(ctx context.Context) (*ledger.Setup, error)
}

type Years interface {
	Years(ctx context.Context) ([]periods.Year, error)
}

type Invoices interface {
	List(ctx context.Context, f invoices.Filter) ([]invoices.Invoice, error)
}

type Incoming interface {
	List(ctx context.Context, f incoming.Filter) ([]incoming.Document, error)
}

type Codes interface {
	List(ctx context.Context) ([]vat.Code, error)
}

type Deps struct {
	DB       *gorm.DB
	Journal  Journal
	Chart    Chart
	Setup    ChartSetup
	Years    Years
	Invoices Invoices
	Incoming Incoming
	Codes    Codes
	// Reports reads VAT movements and party names for the financial
	// reports.
	Reports FinancialReports
	Profile  settingsDomain.CompanyProfileRepository
	Settings settingsDomain.Repository
	Outbox   eventrecord.Enqueuer
	// Version names the software in the audit file.
	Version string
	Now     func() time.Time
}

type Service struct{ d Deps }

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Version == "" {
		d.Version = "1.0"
	}
	return &Service{d: d}
}

func (s *Service) run(ctx context.Context, op string, fn func(ctx context.Context) error) error {
	if err := tenant.WithTenant(ctx, s.d.DB, fn); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// headings finds an account's standard chart heading from the scheme
// the chart was started from; nil for a chart started empty.
func (s *Service) headings(ctx context.Context) (statements.Headings, error) {
	setup, err := s.d.Setup.Get(ctx)
	if err != nil || setup == nil || setup.Scheme == "" {
		return nil, err
	}
	scheme, ok := chartscheme.Lookup(setup.Scheme)
	if !ok {
		return nil, nil
	}
	return func(code string) (statements.Heading, bool) {
		it, ok := scheme.HeadingOf(code)
		return statements.Heading{Code: it.Code, Name: it.Name}, ok
	}, nil
}

func (s *Service) chart(ctx context.Context) ([]ledger.Account, statements.Headings, error) {
	accounts, err := s.d.Chart.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	h, err := s.headings(ctx)
	return accounts, h, err
}

// BalanceSheet is the balance sheet on each date, a column per date in
// the order given. Each column is the trial balance of every line up to
// its date, so it ties to the trial balance; the result not yet closed
// shows apart.
func (s *Service) BalanceSheet(ctx context.Context, dates []time.Time) (statements.BalanceSheet, error) {
	var out statements.BalanceSheet
	if err := statements.CheckColumns(len(dates)); err != nil {
		return out, err
	}
	err := s.run(ctx, "balanceSheet", func(ctx context.Context) error {
		accounts, h, err := s.chart(ctx)
		if err != nil {
			return err
		}
		cols, err := s.d.Journal.BalancesOn(ctx, dates)
		if err != nil {
			return err
		}
		years, err := s.d.Journal.ResultsByYear(ctx, dates)
		if err != nil {
			return err
		}
		out = statements.NewBalanceSheet(dates, accounts, h, cols...)
		out.SplitResult(years)
		return nil
	})
	return out, err
}

// ProfitAndLoss is the profit and loss account of each period, a column
// per period in the order given. A year's closing entry is left out: it
// moves the result, it does not earn or spend.
func (s *Service) ProfitAndLoss(ctx context.Context, ranges []statements.Range) (statements.ProfitAndLoss, error) {
	var out statements.ProfitAndLoss
	if err := statements.CheckColumns(len(ranges)); err != nil {
		return out, err
	}
	spans := make([]journal.Span, len(ranges))
	for i, x := range ranges {
		if x.From.After(x.To) {
			return out, ErrRangeInvalid
		}
		spans[i] = journal.Span{From: x.From, To: x.To}
	}
	err := s.run(ctx, "profitAndLoss", func(ctx context.Context) error {
		accounts, h, err := s.chart(ctx)
		if err != nil {
			return err
		}
		cols, err := s.d.Journal.MovementsIn(ctx, spans)
		if err != nil {
			return err
		}
		out = statements.NewProfitAndLoss(ranges, accounts, h, cols...)
		return nil
	})
	return out, err
}

func (s *Service) currency(ctx context.Context) (string, error) {
	st, err := s.d.Settings.Get(ctx)
	if err != nil || st == nil {
		return "", err
	}
	return st.DefaultCurrency, nil
}

// Ageing is what customers (debtors) or suppliers (creditors) owe or are
// owed on date, per document by age. Documents in another currency than
// the shop's are left out, as the books hold the shop's currency only.
func (s *Service) Ageing(ctx context.Context, side Side, date time.Time) (statements.Ageing, error) {
	var out statements.Ageing
	if side != Debtors && side != Creditors {
		return out, ErrUnknownSide
	}
	err := s.run(ctx, "ageing", func(ctx context.Context) error {
		cur, err := s.currency(ctx)
		if err != nil {
			return err
		}
		var items []statements.OpenItem
		if side == Debtors {
			items, err = s.openInvoices(ctx, cur, date)
		} else {
			items, err = s.openPurchases(ctx, cur, date)
		}
		if err != nil {
			return err
		}
		out = statements.Age(date, items)
		return nil
	})
	return out, err
}

func onOrBefore(t time.Time, date time.Time) bool { return !t.After(date) }

// openInvoices are the issued invoices with money open on date: the
// gross, less the credit notes issued and the payments made by then.
func (s *Service) openInvoices(ctx context.Context, cur string, date time.Time) ([]statements.OpenItem, error) {
	list, err := s.d.Invoices.List(ctx, invoices.Filter{Status: invoices.Issued, WithoutCreditNotes: true, Unlimited: true})
	if err != nil {
		return nil, err
	}
	var out []statements.OpenItem
	for _, inv := range list {
		if inv.IsCreditNote() || inv.IssueDate == nil || !onOrBefore(*inv.IssueDate, date) || (cur != "" && inv.Currency != cur) {
			continue
		}
		open := inv.Totals().Gross
		for _, c := range inv.CreditNotes {
			if onOrBefore(c.IssueDate, date) {
				open += c.GrossMinor
			}
		}
		for _, p := range inv.Payments {
			if onOrBefore(p.PaidOn, date) {
				open -= p.AmountMinor
			}
		}
		item := statements.OpenItem{DocumentID: inv.ID, DocumentType: "invoice", Number: inv.Number, PartyName: inv.BillTo.Name,
			Date: *inv.IssueDate, DueDate: inv.DueDate, Open: open}
		if inv.CustomerID != nil {
			item.PartyID = *inv.CustomerID
		}
		out = append(out, item)
	}
	return out, nil
}

// openPurchases are the booked purchase invoices, receipts and credit
// notes with money open on date; a credit note's is negative.
func (s *Service) openPurchases(ctx context.Context, cur string, date time.Time) ([]statements.OpenItem, error) {
	list, err := s.d.Incoming.List(ctx, incoming.Filter{Status: incoming.Booked, Unlimited: true})
	if err != nil {
		return nil, err
	}
	var out []statements.OpenItem
	for _, d := range list {
		if !d.Kind.Payable() || d.DocumentDate == nil || !onOrBefore(*d.DocumentDate, date) || (cur != "" && d.Currency != cur) {
			continue
		}
		open := d.Owed()
		for _, p := range d.Payments {
			if onOrBefore(p.PaidOn, date) {
				open -= p.AmountMinor
			}
		}
		item := statements.OpenItem{DocumentID: d.ID, DocumentType: "incoming_document", Number: d.Reference, PartyName: d.SupplierName,
			Date: *d.DocumentDate, DueDate: d.DueDate, Open: open}
		if d.SupplierID != nil {
			item.PartyID = *d.SupplierID
		}
		out = append(out, item)
	}
	return out, nil
}

// AuditFile is financial year yearID as an XAF 3.2 file, with journals
// and periods named in lang. Downloading it is recorded.
func (s *Service) AuditFile(ctx context.Context, yearID, lang string) ([]byte, periods.Year, error) {
	var out []byte
	var year periods.Year
	err := s.run(ctx, "auditFile", func(ctx context.Context) error {
		years, err := s.d.Years.Years(ctx)
		if err != nil {
			return err
		}
		found := false
		for _, y := range years {
			if y.ID == yearID {
				year, found = y, true
			}
		}
		if !found {
			return ErrYearNotFound
		}
		in, err := s.auditInput(ctx, year, lang)
		if err != nil {
			return err
		}
		var b bytes.Buffer
		if err := auditfile.Write(&b, in); err != nil {
			return err
		}
		out = b.Bytes()
		return eventrecord.Record(ctx, s.d.Outbox, events.AuditFileExported, year.ID, eventrecord.Data{
			"start_date": year.Start.Format("2006-01-02"), "end_date": year.End.Format("2006-01-02"), "entries": len(in.Entries)})
	})
	return out, year, err
}

func (s *Service) auditInput(ctx context.Context, year periods.Year, lang string) (auditfile.Input, error) {
	in := auditfile.Input{Year: year, Created: s.d.Now().UTC(), Software: "CommerceOS", Version: s.d.Version, Language: lang}
	var err error
	if in.Currency, err = s.currency(ctx); err != nil {
		return in, err
	}
	p, err := s.d.Profile.Get(ctx)
	if err != nil {
		return in, err
	}
	if p != nil {
		name := p.LegalName
		if name == "" {
			name = p.TradingName
		}
		in.Company = auditfile.Company{Ident: p.ChamberOfCommerce, Name: name, TaxCountry: p.Address.Country, TaxRegIdent: p.VATNumber,
			Address: auditfile.Address{Street: p.Address.Street, Number: p.Address.HouseNumber, PostalCode: p.Address.PostalCode,
				City: p.Address.City, Country: p.Address.Country}}
	}
	if in.Accounts, err = s.d.Chart.List(ctx); err != nil {
		return in, err
	}
	if in.VATCodes, err = s.d.Codes.List(ctx); err != nil {
		return in, err
	}
	//events:none AddDate is date arithmetic; reading the reports writes nothing but the audit file export, which records its event
	before := year.Start.AddDate(0, 0, -1)
	opening, err := s.d.Journal.TrialBalance(ctx, nil, &before, nil)
	if err != nil {
		return in, err
	}
	in.Opening = openingLines(in.Accounts, opening)
	if in.Entries, err = s.d.Journal.Between(ctx, year.Start, year.End); err != nil {
		return in, err
	}
	in.Parties, err = s.parties(ctx, in.Entries)
	return in, err
}

// openingLines are the balance sheet accounts' balances before the
// year; what the profit-and-loss accounts held -- the result of earlier
// years not closed -- counts on the result account, so the lines balance.
func openingLines(accounts []ledger.Account, balances []journal.Balance) []auditfile.OpeningLine {
	types := map[string]ledger.Account{}
	var result string
	for _, a := range accounts {
		types[a.ID] = a
		if a.Role == ledger.RoleResult {
			result = a.ID
		}
	}
	sums := map[string]int64{}
	var order []string
	add := func(id string, v int64) {
		if _, ok := sums[id]; !ok {
			order = append(order, id)
		}
		sums[id] += v
	}
	for _, b := range balances {
		v := b.ClosingMinor()
		if a, ok := types[b.AccountID]; ok && a.Type.ProfitAndLoss() && result != "" {
			add(result, v)
			continue
		}
		add(b.AccountID, v)
	}
	var out []auditfile.OpeningLine
	for _, id := range order {
		if sums[id] != 0 {
			out = append(out, auditfile.OpeningLine{AccountID: id, AmountMinor: sums[id]})
		}
	}
	return out
}

// parties are the customers and suppliers the entries' lines name, with
// the names their documents carry.
func (s *Service) parties(ctx context.Context, entries []journal.Entry) ([]auditfile.Party, error) {
	customers, suppliers := map[string]bool{}, map[string]bool{}
	for _, e := range entries {
		for _, l := range e.Lines {
			if l.CustomerID != nil {
				customers[*l.CustomerID] = true
			}
			if l.SupplierID != nil {
				suppliers[*l.SupplierID] = true
			}
		}
	}
	if len(customers) == 0 && len(suppliers) == 0 {
		return nil, nil
	}
	parties := map[string]*auditfile.Party{}
	get := func(id string) *auditfile.Party {
		p, ok := parties[id]
		if !ok {
			p = &auditfile.Party{ID: id, Name: id}
			parties[id] = p
		}
		return p
	}
	if len(customers) > 0 {
		list, err := s.d.Invoices.List(ctx, invoices.Filter{Status: invoices.Issued, Unlimited: true})
		if err != nil {
			return nil, err
		}
		for _, inv := range list {
			if inv.CustomerID != nil && customers[*inv.CustomerID] {
				p := get(*inv.CustomerID)
				p.Customer = true
				if inv.BillTo.Name != "" {
					p.Name, p.Country, p.TaxRegIdent = inv.BillTo.Name, inv.BillTo.Country, inv.BillTo.VATNumber
				}
			}
		}
		for id := range customers {
			get(id).Customer = true
		}
	}
	if len(suppliers) > 0 {
		list, err := s.d.Incoming.List(ctx, incoming.Filter{Unlimited: true})
		if err != nil {
			return nil, err
		}
		for _, d := range list {
			if d.SupplierID != nil && suppliers[*d.SupplierID] && d.SupplierName != "" {
				get(*d.SupplierID).Name = d.SupplierName
			}
		}
		for id := range suppliers {
			get(id).Supplier = true
		}
	}
	out := make([]auditfile.Party, 0, len(parties))
	for _, p := range parties {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// IsNotFound reports the errors a handler answers 404 to.
func IsNotFound(err error) bool { return errors.Is(err, ErrYearNotFound) }
