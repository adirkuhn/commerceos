// Package documents is a sales document as it is printed: who sends it,
// who it is for, its dates and number, the lines and the totals. Built
// from an invoice, credit note or quote, and drawn by a layout.
package documents

import (
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/settings"
)

type Kind string

const (
	KindInvoice    Kind = "invoice"
	KindCreditNote Kind = "credit_note"
	KindQuote      Kind = "quote"
)

// Languages a document can be printed in; anything else reads as English.
var Languages = []string{"en", "nl", "pt-BR"}

// Party is who a document is for: a name and the address lines under it.
type Party struct {
	Name      string
	Lines     []string
	VATNumber string
}

// Sender is the shop: its name, address and the details printed in the
// footer.
type Sender struct {
	Party
	LegalName         string
	Email             string
	Phone             string
	Website           string
	ChamberOfCommerce string
	IBAN              string
	BIC               string
	BankAccountName   string
	// SmallBusinessScheme: no VAT is charged (Dutch KOR).
	SmallBusinessScheme bool
}

type Line struct {
	Description        string
	QuantityMilli      int64
	UnitPriceMinor     int64
	VATRateBasisPoints int
	AmountMinor        int64
}

type RateTotal struct {
	RateBasisPoints int
	Net, VAT        int64
}

type Document struct {
	Kind     Kind
	Language string
	// Number is "" for a draft (Draft true).
	Number        string
	Draft         bool
	Date          *time.Time
	DueDate       *time.Time
	ValidUntil    *time.Time
	Reference     string
	CreditsNumber string
	Sender        Sender
	Recipient     Party
	Currency      string
	// PricesIncludeTax: line prices include VAT.
	PricesIncludeTax bool
	Lines            []Line
	Net, VAT, Gross  int64
	ByRate           []RateTotal
	Notes            string
	// Payable: the document asks to be paid (an invoice, not a credit note
	// or a quote), so the payment details are printed.
	Payable bool
}

// SenderFrom is the shop's company profile as printed.
func SenderFrom(p settings.CompanyProfile) Sender {
	name := p.TradingName
	if strings.TrimSpace(name) == "" {
		name = p.LegalName
	}
	return Sender{
		Party: Party{Name: name, VATNumber: p.VATNumber, Lines: nonEmpty(
			strings.TrimSpace(p.Address.Street+" "+p.Address.HouseNumber),
			strings.TrimSpace(p.Address.PostalCode+" "+p.Address.City),
		)},
		LegalName: p.LegalName, Email: p.Email, Phone: p.Phone, Website: p.Website, ChamberOfCommerce: p.ChamberOfCommerce,
		IBAN: p.IBAN, BIC: p.BIC, BankAccountName: p.BankAccountName, SmallBusinessScheme: p.SmallBusinessScheme,
	}
}

// FromInvoice is an invoice or credit note as printed.
func FromInvoice(inv invoices.Invoice, sender Sender) Document {
	b := inv.BillTo
	d := Document{
		Kind: KindInvoice, Language: language(inv.Language), Number: inv.Number, Draft: inv.Status != invoices.Issued,
		Date: inv.IssueDate, DueDate: inv.DueDate, Reference: inv.Reference, Sender: sender,
		Recipient: Party{Name: b.Name, VATNumber: b.VATNumber, Lines: nonEmpty(b.Attention, b.Address1, b.Address2, strings.TrimSpace(b.Postcode+" "+b.City), b.Country)},
		Currency:  inv.Currency, PricesIncludeTax: inv.PricesIncludeTax, Notes: inv.Notes,
	}
	if inv.IsCreditNote() {
		d.Kind, d.CreditsNumber = KindCreditNote, inv.CreditsNumber
	} else {
		d.Payable = true
	}
	for _, l := range inv.Lines {
		d.Lines = append(d.Lines, Line{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor,
			VATRateBasisPoints: l.VATRateBasisPoints, AmountMinor: l.Amount()})
	}
	d.total()
	return d
}

// FromQuote is a quote as printed. Its lines are named by the caller
// (a product line's name lives in the catalog); to is who it is for.
func FromQuote(q quotes.Quote, lines []Line, to Party, lang string, sender Sender) Document {
	date := q.QuoteDate
	d := Document{
		Kind: KindQuote, Language: language(lang), Draft: q.IsDraft(), Date: &date, ValidUntil: q.ValidUntil, Reference: q.ReferenceText,
		Sender: sender, Recipient: to, Currency: q.CurrencyCode, PricesIncludeTax: q.PricesIncludeTax,
	}
	if !q.IsDraft() {
		d.Number = quotes.Reference(q.Number)
	}
	for _, l := range lines {
		l.AmountMinor = invoices.Line{QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor}.Amount()
		d.Lines = append(d.Lines, l)
	}
	d.total()
	return d
}

// total works the totals out as an invoice does, so a printed quote adds
// up like the invoice that follows it.
func (d *Document) total() {
	inv := invoices.Invoice{PricesIncludeTax: d.PricesIncludeTax}
	for _, l := range d.Lines {
		inv.Lines = append(inv.Lines, invoices.Line{QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, VATRateBasisPoints: l.VATRateBasisPoints})
	}
	t := inv.Totals()
	d.Net, d.VAT, d.Gross = t.Net, t.VAT, t.Gross
	d.ByRate = nil
	for _, r := range t.ByRate {
		d.ByRate = append(d.ByRate, RateTotal{RateBasisPoints: r.RateBasisPoints, Net: r.Net, VAT: r.VAT})
	}
}

func language(l string) string {
	for _, known := range Languages {
		if l == known {
			return l
		}
	}
	return "en"
}

func nonEmpty(values ...string) []string {
	var out []string
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
