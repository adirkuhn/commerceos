//events:delegated application/invoices CorrectImportedSale records invoices.invoice.import_corrected; this file only reads (Store.Links)

package mbimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The check of the sales invoices imported before #301 -- sent from
// Moneybird, credit notes and sales invoiced elsewhere, paid or not --
// whose lines were worked out from a unit price rounded to the cent: each
// is read in Moneybird again (through moneybird_import_links) and compared
// with what Moneybird charged (mbimport.Charged.Charges). A page at a time,
// so ten thousand invoices are a hundred requests over as many calls, each
// waiting out Moneybird's rate limit itself. Applying corrects the lines
// in place (application/invoices CorrectImportedSale); an invoice booked
// in a closed year or filed VAT period is only listed. The payment is
// never taken as proof of the right total: without Moneybird the shop
// types it from the PDF (TypeInvoiceTotal).

// Sales are the shop's invoices the check reads and corrects
// (application/invoices, through infrastructure/mbimporttargets.Sales).
type Sales interface {
	// ImportedSales reads the invoices of ids that are issued and recorded
	// from elsewhere, each with whether it is booked in a filed period;
	// the others are left out.
	ImportedSales(ctx context.Context, ids []string) ([]ImportedSale, error)
	// CorrectImportedSale gives the invoice's lines, one for one, the
	// amounts charged; typed says they were typed from its PDF. Changed is
	// false when it had them already.
	CorrectImportedSale(ctx context.Context, id string, charges []invoices.LineCharge, typed bool) (*ImportedCorrection, error)
}

// ImportedSale is an imported invoice as stored, and whether it is booked
// in a closed year or filed VAT period.
type ImportedSale struct {
	Invoice invoices.Invoice
	Filed   bool
}

// ImportedCorrection is what correcting an invoice did.
type ImportedCorrection struct {
	Invoice invoices.Invoice
	Before  invoices.Totals
	After   invoices.Totals
	Changed bool
}

var (
	// ErrTotalsCheckOff: the service was built without Sales.
	ErrTotalsCheckOff = errors.New("mbimport: the check of imported invoice totals is not set up in this service")
	// ErrInvoiceNotImported: the invoice is not a sale the import
	// recorded.
	ErrInvoiceNotImported = errs.New("MONEYBIRD_IMPORT_INVOICE_NOT_IMPORTED", "this invoice was not imported from Moneybird")
	// ErrTypedNotNeeded: Moneybird has the invoice; its own amounts are
	// taken, not a total typed in.
	ErrTypedNotNeeded = errs.New("MONEYBIRD_IMPORT_TYPED_NOT_NEEDED", "Moneybird has this invoice: correct it with Moneybird's amounts")
)

const (
	// TotalsPage is how many invoices a check reads by default, MaxTotalsPage
	// the most: one or a few of Moneybird's requests of 100 records.
	TotalsPage    = 100
	MaxTotalsPage = 500
)

// TotalCase is an imported invoice whose total (or net or VAT) is not, or
// may not be, Moneybird's.
type TotalCase struct {
	InvoiceID string
	Number    string
	Currency  string
	Status    mbimport.TotalStatus
	// Before is the invoice's totals as stored; Right Moneybird's (or the
	// typed one's), nil when not known.
	Before invoices.Totals
	Right  *invoices.Totals
	// Paid is what was received for it, less what was paid back; State
	// how it is paid now, StateAfter and BalanceAfter with the right
	// totals (when known).
	Paid         int64
	State        invoices.PaymentState
	StateAfter   invoices.PaymentState
	BalanceAfter int64
	// Rates are the invoice's VAT rates in basis points, for a total typed
	// per rate.
	Rates []int
	// Applied: corrected by this call; Error says why it was not.
	Applied bool
	Error   string
}

// Difference is the right total less the stored one; 0 when not known.
func (c TotalCase) Difference() int64 {
	if c.Right == nil {
		return 0
	}
	return c.Right.Gross - c.Before.Gross
}

// TotalCheck is a page of the check.
type TotalCheck struct {
	// Connected: Moneybird could be read (a token is saved and accepted).
	Connected bool
	// Checked is how many invoices this page read, Total how many sales
	// the import linked in all.
	Checked int
	Total   int
	// NextCursor goes on after this page; "" when it was the last.
	NextCursor string
	Cases      []TotalCase
}

// saleLink is an invoice the import linked to a Moneybird sale.
type saleLink struct {
	invoiceID string
	kind      string
	source    mbimport.ID
}

// salePath is the Moneybird path of a link kind's records.
var salePath = map[string]string{linkSalesInvoice: "sales_invoices", linkExternalSale: "external_sales_invoices"}

// saleLinks are the latest import's sales, by invoice id; admin "" when
// the shop never imported.
func (s *Service) saleLinks(ctx context.Context) (string, []saleLink, error) {
	var admin string
	var out []saleLink
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		j, err := s.d.Store.Latest(ctx)
		if errors.Is(err, mbimport.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		admin = j.AdministrationID
		seen := map[string]bool{}
		for _, kind := range []string{linkSalesInvoice, linkExternalSale} {
			links, err := s.d.Store.Links(ctx, admin, kind)
			if err != nil {
				return err
			}
			for _, l := range links {
				if l.TargetID == "" || seen[l.TargetID] {
					continue
				}
				seen[l.TargetID] = true
				out = append(out, saleLink{invoiceID: l.TargetID, kind: kind, source: l.SourceID})
			}
		}
		return nil
	})
	sort.Slice(out, func(a, b int) bool { return out[a].invoiceID < out[b].invoiceID })
	return admin, out, err
}

// CheckInvoiceTotals checks a page of the imported sales, after cursor ("" from
// the first), at most limit (TotalsPage when 0): those whose total, net or
// VAT is not Moneybird's, and those that cannot be compared but may be off
// (invoices.Invoice.MayBeOffByRounding). Nothing changes.
func (s *Service) CheckInvoiceTotals(ctx context.Context, cursor string, limit int) (*TotalCheck, error) {
	if s.d.Sales == nil {
		return nil, ErrTotalsCheckOff
	}
	if limit <= 0 {
		limit = TotalsPage
	}
	limit = min(limit, MaxTotalsPage)
	admin, links, err := s.saleLinks(ctx)
	if err != nil {
		return nil, fmt.Errorf("checkInvoiceTotals: %w", err)
	}
	start := sort.Search(len(links), func(i int) bool { return links[i].invoiceID > cursor })
	page := links[start:min(start+limit, len(links))]
	out := TotalCheck{Checked: len(page), Total: len(links), Cases: []TotalCase{}}
	if start+len(page) < len(links) {
		out.NextCursor = page[len(page)-1].invoiceID
	}
	found, connected, err := s.judge(ctx, admin, page)
	if err != nil {
		return nil, fmt.Errorf("checkInvoiceTotals: %w", err)
	}
	out.Connected = connected
	for _, j := range found {
		if j.listed {
			out.Cases = append(out.Cases, j.c)
		}
	}
	return &out, nil
}

// CorrectInvoiceTotals corrects the invoices of ids (at most MaxTotalsPage)
// that the check finds Moneybird's amounts for, each looked at again
// first and corrected in its own transaction: a case that cannot be says
// why and the others go on; one in a filed period, or not compared, is
// listed only. Run again it changes nothing more.
func (s *Service) CorrectInvoiceTotals(ctx context.Context, ids []string) (*TotalCheck, error) {
	if s.d.Sales == nil {
		return nil, ErrTotalsCheckOff
	}
	admin, links, err := s.saleLinks(ctx)
	if err != nil {
		return nil, fmt.Errorf("correctInvoiceTotals: %w", err)
	}
	want := map[string]bool{}
	for _, id := range ids[:min(len(ids), MaxTotalsPage)] {
		want[id] = true
	}
	var page []saleLink
	for _, l := range links {
		if want[l.invoiceID] {
			page = append(page, l)
		}
	}
	found, connected, err := s.judge(ctx, admin, page)
	if err != nil {
		return nil, fmt.Errorf("correctInvoiceTotals: %w", err)
	}
	out := TotalCheck{Connected: connected, Checked: len(page), Total: len(links), Cases: []TotalCase{}}
	for _, j := range found {
		if !j.listed {
			continue
		}
		if j.c.Status == mbimport.TotalCorrect {
			if err := s.apply(ctx, &j.c, j.charges, false); err != nil {
				return nil, fmt.Errorf("correctInvoiceTotals: %w", err)
			}
		}
		out.Cases = append(out.Cases, j.c)
	}
	return &out, nil
}

// TypeInvoiceTotal corrects an imported invoice Moneybird cannot give the
// amounts of (not connected, not found, check by hand) to the right total
// typed from its PDF: gross, and with more than one VAT rate the gross of
// each rate (perRate, by rate in basis points). The cents are spread over
// its lines as Moneybird's own amounts are (mbimport.TypedCharges); only a
// difference of rounding is taken.
func (s *Service) TypeInvoiceTotal(ctx context.Context, invoiceID string, gross int64, perRate map[int]int64) (*TotalCase, error) {
	if s.d.Sales == nil {
		return nil, ErrTotalsCheckOff
	}
	admin, links, err := s.saleLinks(ctx)
	if err != nil {
		return nil, fmt.Errorf("typeInvoiceTotal: %w", err)
	}
	var page []saleLink
	for _, l := range links {
		if l.invoiceID == invoiceID {
			page = append(page, l)
		}
	}
	found, _, err := s.judge(ctx, admin, page)
	if err != nil {
		return nil, fmt.Errorf("typeInvoiceTotal: %w", err)
	}
	if len(found) == 0 {
		return nil, ErrInvoiceNotImported
	}
	j := found[0]
	switch {
	case j.c.Status == mbimport.TotalFiled:
		return nil, invoices.ErrImportPeriodFiled
	case !j.c.Status.Typeable():
		return nil, ErrTypedNotNeeded
	}
	inv := j.sale.Invoice
	lines := make([]mbimport.TypedLine, len(inv.Lines))
	for i, l := range inv.Lines {
		lines[i] = mbimport.TypedLine{AmountMinor: inv.LineAmount(l), RateBP: l.VATRateBasisPoints}
	}
	got, err := mbimport.TypedCharges(lines, inv.PricesIncludeTax, gross, perRate)
	if err != nil {
		return nil, err
	}
	c := j.c
	if err := s.apply(ctx, &c, lineCharges(got), true); err != nil {
		return nil, fmt.Errorf("typeInvoiceTotal: %w", err)
	}
	if c.Error != "" {
		return nil, fmt.Errorf("typeInvoiceTotal: %s", c.Error)
	}
	return &c, nil
}

// apply corrects c's invoice to charges; a refusal is kept as c.Error.
func (s *Service) apply(ctx context.Context, c *TotalCase, charges []invoices.LineCharge, typed bool) error {
	done, err := s.d.Sales.CorrectImportedSale(ctx, c.InvoiceID, charges, typed)
	var coded *errs.Coded
	switch {
	case errors.As(err, &coded):
		c.Error = err.Error()
		return nil
	case err != nil:
		return err
	}
	after := done.After
	c.Right, c.Applied = &after, done.Changed
	settled := done.Invoice.Settlement(s.d.Now())
	c.State, c.StateAfter, c.BalanceAfter = settled.State, settled.State, settled.Balance
	return nil
}

// judged is an imported invoice as the check found it: its case, whether
// it is listed, and Moneybird's amounts for its lines when known.
type judged struct {
	sale    ImportedSale
	c       TotalCase
	listed  bool
	charges []invoices.LineCharge
}

// judge compares the invoices of page that are imported sales with their
// Moneybird records; connected is false when Moneybird cannot be read.
func (s *Service) judge(ctx context.Context, admin string, page []saleLink) ([]judged, bool, error) {
	if len(page) == 0 {
		return nil, false, nil
	}
	ids := make([]string, len(page))
	for i, l := range page {
		ids[i] = l.invoiceID
	}
	sales, err := s.d.Sales.ImportedSales(ctx, ids)
	if err != nil {
		return nil, false, err
	}
	byID := make(map[string]ImportedSale, len(sales))
	for _, sale := range sales {
		byID[sale.Invoice.ID] = sale
	}
	var wanted []saleLink
	for _, l := range page {
		if _, ok := byID[l.invoiceID]; ok {
			wanted = append(wanted, l)
		}
	}
	records, connected, err := s.saleRecords(ctx, admin, wanted)
	if err != nil {
		return nil, false, err
	}
	out := make([]judged, 0, len(wanted))
	for _, l := range wanted {
		raw, ok := records[l.kind+"/"+string(l.source)]
		out = append(out, s.judgeOne(byID[l.invoiceID], l.kind, raw, ok, connected))
	}
	return out, connected, nil
}

// saleRecords reads the links' Moneybird records, by kind and id, a
// batch at a time; connected is false without a token Moneybird accepts.
func (s *Service) saleRecords(ctx context.Context, admin string, links []saleLink) (map[string]json.RawMessage, bool, error) {
	if len(links) == 0 {
		return nil, true, nil
	}
	t, _, err := s.tokenFor(ctx, "")
	if errors.Is(err, mbimport.ErrTokenRequired) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	reader := s.d.Source.Open(t)
	byKind := map[string][]mbimport.ID{}
	for _, l := range links {
		byKind[l.kind] = append(byKind[l.kind], l.source)
	}
	out := map[string]json.RawMessage{}
	for _, kind := range []string{linkSalesInvoice, linkExternalSale} {
		todo := byKind[kind]
		for start := 0; start < len(todo); start += batch {
			raws, err := reader.FetchByIDs(ctx, admin, salePath[kind], todo[start:min(start+batch, len(todo))])
			if errors.Is(err, mbimport.ErrTokenRejected) {
				return nil, false, nil
			}
			if err != nil {
				return nil, false, err
			}
			for _, raw := range raws {
				out[kind+"/"+string(idOf(raw))] = raw
			}
		}
	}
	return out, true, nil
}

// chargedOf reads a sale's record as Moneybird charged it.
func chargedOf(kind string, raw json.RawMessage) (mbimport.Charged, error) {
	if kind == linkExternalSale {
		var e mbimport.ExternalSalesInvoice
		if err := json.Unmarshal(raw, &e); err != nil {
			return mbimport.Charged{}, errNotReadable
		}
		return mbimport.Charged{Details: e.Details, TaxTotals: e.TaxTotals, PricesIncludeTax: e.PricesAreInclTax != nil && *e.PricesAreInclTax,
			TotalInclTax: e.Total}, nil
	}
	var inv mbimport.SalesInvoice
	if err := json.Unmarshal(raw, &inv); err != nil {
		return mbimport.Charged{}, errNotReadable
	}
	return mbimport.Charged{Details: inv.Details, TaxTotals: inv.TaxTotals, PricesIncludeTax: inv.PricesAreInclTax != nil && *inv.PricesAreInclTax,
		Discount: inv.Discount, TotalInclTax: inv.Total}, nil
}

// judgeOne compares one invoice with its record (found false: none).
func (s *Service) judgeOne(sale ImportedSale, kind string, raw json.RawMessage, found, connected bool) judged {
	inv := sale.Invoice
	today := s.d.Now()
	before := inv.Totals()
	settled := inv.Settlement(today)
	j := judged{sale: sale, c: TotalCase{InvoiceID: inv.ID, Number: inv.Number, Currency: inv.Currency, Before: before,
		Paid: settled.Paid, State: settled.State}}
	seen := map[int]bool{}
	for _, l := range inv.Lines {
		if !seen[l.VATRateBasisPoints] {
			seen[l.VATRateBasisPoints] = true
			j.c.Rates = append(j.c.Rates, l.VATRateBasisPoints)
		}
	}
	var want *int64
	if found {
		got, ok := moneybirdCharges(inv, kind, raw)
		if !ok {
			want = recordTotal(kind, raw)
		}
		if ok {
			if got.Differs() {
				w := got.Want
				want = &w
			} else if fixed, err := inv.ChargedAs(lineCharges(got)); err == nil {
				j.charges = lineCharges(got)
				right := fixed.Totals()
				after := fixed.Settlement(today)
				j.c.Right, j.c.StateAfter, j.c.BalanceAfter = &right, after.State, after.Balance
			}
		}
	}
	j.c.Status = mbimport.TotalStatusOf(connected, found, j.charges != nil, sale.Filed)
	switch {
	case j.c.Right != nil:
		j.listed = invoices.TotalsDiffer(before, *j.c.Right)
	case want != nil && *want != before.Gross:
		j.listed = true
	default:
		j.listed = inv.MayBeOffByRounding(today)
	}
	return j
}

// moneybirdCharges are Moneybird's amounts for the invoice's lines, read
// with each line's VAT rate as stored here; false when the record's lines
// are not the invoice's one for one, or cannot be read.
func moneybirdCharges(inv invoices.Invoice, kind string, raw json.RawMessage) (mbimport.Charges, bool) {
	c, err := chargedOf(kind, raw)
	if err != nil || len(c.Details) != len(inv.Lines) {
		return mbimport.Charges{}, false
	}
	c.Rates = make([]int, len(inv.Lines))
	for i, l := range inv.Lines {
		c.Rates[i] = l.VATRateBasisPoints
	}
	got, err := c.Charges()
	return got, err == nil
}

func lineCharges(c mbimport.Charges) []invoices.LineCharge {
	out := make([]invoices.LineCharge, len(c.Lines))
	for i, l := range c.Lines {
		out[i] = invoices.LineCharge{Net: l.Net, VAT: l.VAT}
	}
	return out
}

// recordTotal is a record's total incl. VAT in cents; nil when it cannot
// be read.
func recordTotal(kind string, raw json.RawMessage) *int64 {
	c, err := chargedOf(kind, raw)
	if err != nil || c.TotalInclTax == "" {
		return nil
	}
	n, err := mbimport.Minor(c.TotalInclTax)
	if err != nil {
		return nil
	}
	return &n
}
