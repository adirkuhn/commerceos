// Package documents is a sales document as it is printed: who sends it,
// who it is for, its dates and number, the lines and the totals. Built
// from an invoice, credit note or quote, and drawn by a layout.
package documents

import (
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/domain/settings"
)

type Kind string

const (
	KindInvoice    Kind = "invoice"
	KindCreditNote Kind = "credit_note"
	KindQuote      Kind = "quote"
	// KindOrder is an order confirmation.
	KindOrder Kind = "order"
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
	// ReplyTo is where answers to its emails go, when not to Email.
	ReplyTo string
	// Logo, when set, prints in place of the layout's: a sender
	// identity's own.
	Logo *Logo
}

// Logo is a PNG or JPEG image.
type Logo struct {
	ContentType string
	Data        []byte
}

type Line struct {
	// Description is "" on a shipping or fee line without a name of its
	// own (Shipping, Fee), named in the document's language when printed.
	Shipping       bool
	Fee            bool
	Description    string
	QuantityMilli  int64
	UnitPriceMinor int64
	// UnitPriceE4 is the unit price printed, in ten-thousandths of the
	// currency, when it need not be whole cents (an invoice line copied
	// from an order: its amount over its quantity); 0 prints
	// UnitPriceMinor.
	UnitPriceE4        int64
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
	// LayoutID is the layout picked for it; nil prints in its type's
	// default.
	LayoutID *string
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
	// RecipientEmail is where the document is sent by default.
	RecipientEmail string
	Currency       string
	// PricesIncludeTax: line prices include VAT.
	PricesIncludeTax bool
	// Discount is an order-level discount the lines already carry (their
	// prices are after it), printed under them; 0 for none.
	Discount        int64
	Lines           []Line
	Net, VAT, Gross int64
	ByRate          []RateTotal
	Notes           string
	// PaymentReference is what the customer mentions when paying: an RF
	// reference (see invoices.RFReference) or the number. Set for issued
	// invoices only.
	PaymentReference string
	// Unpaid is what is still to be paid: the total until issued, then
	// the total less payments and credit notes.
	Unpaid int64
	// PaymentText asks to be paid, as printed under an invoice: its
	// workflow's text with the values filled in (FillPaymentText).
	PaymentText string
	// Payable: the document asks to be paid (an invoice, not a credit note
	// or a quote), so the payment details are printed.
	Payable bool
	// Signatures close a signed quote on a page of their own: who signed,
	// when and from where.
	Signatures []Signature
	// SenderIdentityID is the sender identity it goes out as (Sender);
	// nil is the company profile.
	SenderIdentityID *string
	// Fields are the shop's custom fields it prints, in its language
	// (domain/customfields), after its references.
	Fields []Field
	// OrderNumber is the number the customer knows the invoice's order by,
	// "" without one; CustomerFirstName the customer's first name, "" for
	// a company or a walk-in customer. Its email names them (#409).
	OrderNumber       string
	CustomerFirstName string
}

// Field is a custom field as a document prints it.
type Field struct {
	Label string
	Value string
}

// Signature is a signature printed on a signed document.
type Signature struct {
	Name, Email string
	// Image is the PNG drawn.
	Image         []byte
	IP, UserAgent string
	SignedAt      time.Time
	// Shop: signed for the shop, not by the customer.
	Shop bool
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

// SenderAs is the shop as printed when it sends as identity id: the
// company profile with the identity's own details over it (nil id: the
// company profile alone).
func SenderAs(p settings.CompanyProfile, id *senders.Identity) Sender {
	if id == nil {
		return SenderFrom(p)
	}
	s := SenderFrom(id.Over(p))
	s.ReplyTo = id.ReplyTo
	if id.Logo != nil {
		s.Logo = &Logo{ContentType: id.Logo.ContentType, Data: id.Logo.Data}
	}
	return s
}

// FromInvoice is an invoice or credit note as printed.
func FromInvoice(inv invoices.Invoice, sender Sender) Document {
	b := inv.BillTo
	d := Document{
		Kind: KindInvoice, Language: language(inv.Language), Number: inv.Number, Draft: inv.Status != invoices.Issued,
		Date: inv.IssueDate, DueDate: inv.DueDate, Reference: inv.Reference, Sender: sender, LayoutID: inv.LayoutID,
		Recipient: Party{Name: b.Name, VATNumber: b.VATNumber, Lines: nonEmpty(b.Attention, b.Address1, b.Address2, strings.TrimSpace(b.Postcode+" "+b.City), b.Country)},
		Currency:  inv.Currency, PricesIncludeTax: inv.PricesIncludeTax, Notes: inv.Notes, RecipientEmail: b.Email,
	}
	if inv.IsCreditNote() {
		d.Kind, d.CreditsNumber = KindCreditNote, inv.CreditsNumber
	} else {
		d.Payable = true
		d.PaymentReference = inv.PaymentReference()
	}
	for _, l := range inv.Lines {
		d.Lines = append(d.Lines, Line{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor,
			UnitPriceE4: l.UnitPriceE4(inv.PricesIncludeTax), VATRateBasisPoints: l.VATRateBasisPoints, AmountMinor: inv.LineAmount(l)})
	}
	// The invoice's own totals: a copied line counts as charged.
	d.setTotals(inv.Totals())
	d.Unpaid = d.Gross
	if inv.Status == invoices.Issued {
		d.Unpaid = inv.Settlement(time.Time{}).Balance
	}
	return d
}

// FromQuote is a quote as printed. Its lines are named by the caller
// (a product line's name lives in the catalog); to is who it is for.
func FromQuote(q quotes.Quote, lines []Line, to Party, lang string, sender Sender) Document {
	date := q.QuoteDate
	d := Document{
		Kind: KindQuote, Language: language(lang), Draft: q.IsDraft(), Date: &date, ValidUntil: q.ValidUntil, Reference: q.ReferenceText,
		Sender: sender, Recipient: to, Currency: q.CurrencyCode, PricesIncludeTax: q.PricesIncludeTax, LayoutID: q.LayoutID,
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

// FromOrder is a sales order as its confirmation, from all its lines:
// goods, then shipping and fees. The order's own totals stand (they are
// what was agreed); each line's VAT rate is read back from its totals and
// set to the nearest of rates (the shop's VAT rates). Prices include VAT
// as the goods' do; a line stored the other way is shown that way too.
func FromOrder(o oms.SalesOrder, items []oms.SalesOrderLineItem, rates []int, lang string, sender Sender) Document {
	day := time.Date(o.OccurredAt.Year(), o.OccurredAt.Month(), o.OccurredAt.Day(), 0, 0, 0, 0, time.UTC)
	b := o.Billing
	person := strings.TrimSpace(b.FirstName + " " + b.LastName)
	to := Party{Name: person}
	var lines []string
	if b.Company != "" {
		to.Name, lines = b.Company, nonEmpty(person)
	}
	to.Lines = append(lines, nonEmpty(b.Address1, b.Address2, strings.TrimSpace(b.Postcode+" "+b.City), b.Country)...)
	d := Document{
		Kind: KindOrder, Language: language(lang), Number: o.Number, Date: &day, Reference: o.CustomerReference, LayoutID: o.LayoutID,
		Sender: sender, Recipient: to, RecipientEmail: strings.TrimSpace(b.Email), Currency: o.CurrencyCode,
		Gross: o.TotalMinorUnits, VAT: o.TaxTotalMinorUnits, Net: o.TotalMinorUnits - o.TaxTotalMinorUnits,
		Discount: o.DiscountTotalMinorUnits,
	}
	goods, _ := oms.SplitLines(items)
	incl := len(goods) == 0 || goods[0].TotalIncludesTax
	d.PricesIncludeTax = incl
	byRate := map[int]*RateTotal{}
	var order []int
	for _, li := range items {
		net, tax := li.TotalExclTax(), li.TotalTaxMinorUnits
		rate := nearestRate(abs64(net), abs64(tax), rates)
		amount, price := net, li.PriceMinorUnits
		if incl {
			amount = net + tax
		}
		if li.TotalIncludesTax != incl && li.Quantity > 0 {
			price = amount / li.Quantity
		}
		line := Line{Description: li.Name, QuantityMilli: li.Quantity * 1000, UnitPriceMinor: price, VATRateBasisPoints: rate, AmountMinor: amount}
		if li.IsCharge() {
			line.QuantityMilli, line.UnitPriceMinor = 1000, amount
			if strings.TrimSpace(li.Name) == "" {
				line.Shipping, line.Fee = li.Kind == oms.LineKindShipping, li.Kind == oms.LineKindFee
			}
		}
		d.Lines = append(d.Lines, line)
		if net == 0 && tax == 0 {
			continue
		}
		r, ok := byRate[rate]
		if !ok {
			r = &RateTotal{RateBasisPoints: rate}
			byRate[rate] = r
			order = append(order, rate)
		}
		r.Net += net
		r.VAT += tax
	}
	for _, rate := range order {
		d.ByRate = append(d.ByRate, *byRate[rate])
	}
	return d
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// nearestRate is the rate vat on net works out to, set to the nearest of
// rates when one is within a percentage point (rounding to the cent
// moves it a little).
func nearestRate(net, vat int64, rates []int) int {
	if net <= 0 || vat <= 0 {
		return 0
	}
	exact := int((vat*10000 + net/2) / net)
	best, gap := exact, 101
	for _, r := range rates {
		if g := abs(r - exact); g < gap {
			best, gap = r, g
		}
	}
	return best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// total works the totals out as an invoice does, so a printed quote adds
// up like the invoice that follows it.
func (d *Document) total() {
	inv := invoices.Invoice{PricesIncludeTax: d.PricesIncludeTax}
	for _, l := range d.Lines {
		inv.Lines = append(inv.Lines, invoices.Line{QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, VATRateBasisPoints: l.VATRateBasisPoints})
	}
	d.setTotals(inv.Totals())
}

func (d *Document) setTotals(t invoices.Totals) {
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
