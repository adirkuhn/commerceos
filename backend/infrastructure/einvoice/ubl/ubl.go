// Package ubl writes a sales invoice or credit note as a UBL 2.1 file
// following the European standard EN 16931 in the Peppol BIS Billing 3.0
// flavour, so the customer's software can read it by itself. The invoice's
// PDF goes inside it.
package ubl

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
)

const (
	customizationID = "urn:cen.eu:en16931:2017#compliant#urn:fdc:peppol.eu:2017:poacc:billing:3.0"
	profileID       = "urn:fdc:peppol.eu:2017:poacc:billing:01:1.0"
	// invoiceTypeCode is a commercial invoice; creditNoteTypeCode a credit
	// note (UNTDID 1001).
	invoiceTypeCode    = "380"
	creditNoteTypeCode = "381"
	// unitCode is "one" (UN/ECE rec 20): our lines count pieces.
	unitCode = "C62"
	// creditTransfer and sepaCreditTransfer are payment means (UNTDID 4461).
	creditTransfer     = "30"
	sepaCreditTransfer = "58"
)

// ErrNotIssued: only an issued invoice has a UBL file.
var ErrNotIssued = errors.New("ubl: only an issued invoice can be written")

// File is a document that goes inside the UBL file, such as the PDF.
type File struct {
	Name string
	Data []byte
}

// Input is what the UBL file is made of.
type Input struct {
	Invoice invoices.Invoice
	Seller  settings.CompanyProfile
	// Codes are the shop's VAT codes; a line's code says its VAT category.
	Codes []vat.Code
	// PDF is the invoice as printed; nil leaves it out.
	PDF *File
}

// Filename is the name the UBL file is saved under.
func Filename(inv invoices.Invoice) string {
	return "invoice-" + safeName(inv.Number) + ".xml"
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		}
		return '-'
	}, s)
}

// Write is the invoice (or credit note) as a UBL file.
func Write(in Input) ([]byte, error) {
	inv := in.Invoice
	if inv.Status != invoices.Issued || inv.Number == "" || inv.IssueDate == nil {
		return nil, ErrNotIssued
	}
	credit := inv.IsCreditNote()
	// A credit note's lines are negative here; in UBL it states positive
	// amounts and is a credit note by its type.
	sign := int64(1)
	if credit {
		sign = -1
	}
	lines, cats := linesOf(inv, in.Codes, sign)
	doc := document{
		CBC:             "urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2",
		CAC:             "urn:oasis:names:specification:ubl:schema:xsd:CommonAggregateComponents-2",
		CustomizationID: customizationID, ProfileID: profileID,
		ID: inv.Number, IssueDate: day(*inv.IssueDate),
		Note:     strings.TrimSpace(inv.Notes),
		Currency: inv.Currency, BuyerReference: buyerReference(inv),
		Supplier: party{Party: seller(in.Seller)},
		Customer: party{Party: buyer(inv.BillTo)},
	}
	if credit {
		doc.XMLName = xml.Name{Local: "CreditNote"}
		doc.XMLNS = "urn:oasis:names:specification:ubl:schema:xsd:CreditNote-2"
		doc.CreditNoteTypeCode = creditNoteTypeCode
		if inv.CreditsNumber != "" {
			doc.BillingReference = &billingReference{Invoice: idOnly{ID: inv.CreditsNumber}}
		}
	} else {
		doc.XMLName = xml.Name{Local: "Invoice"}
		doc.XMLNS = "urn:oasis:names:specification:ubl:schema:xsd:Invoice-2"
		doc.InvoiceTypeCode = invoiceTypeCode
		if inv.DueDate != nil {
			doc.DueDate = day(*inv.DueDate)
		}
	}
	if inv.Reference != "" {
		doc.OrderReference = &idOnly{ID: inv.Reference}
	}
	if in.PDF != nil {
		doc.Attachment = &docReference{ID: inv.Number, Attachment: attachment{Binary: binary{
			MimeCode: "application/pdf", Filename: in.PDF.Name, Value: base64.StdEncoding.EncodeToString(in.PDF.Data)}}}
	}
	if iban := compact(in.Seller.IBAN); iban != "" && !credit {
		means := &paymentMeans{Code: creditTransfer, PaymentID: inv.PaymentReference(),
			Account: account{ID: iban, Name: firstNonEmpty(in.Seller.BankAccountName, in.Seller.LegalName)}}
		if strings.HasPrefix(iban, "NL") || isSEPA(iban) {
			means.Code = sepaCreditTransfer
		}
		if bic := compact(in.Seller.BIC); bic != "" {
			means.Account.Branch = &idOnly{ID: bic}
		}
		doc.PaymentMeans = means
	}
	if inv.DueDate != nil && !credit && inv.PaymentTermDays > 0 {
		doc.PaymentTerms = &note{Note: fmt.Sprintf("%d days", inv.PaymentTermDays)}
	}
	var net, tax int64
	total := taxTotal{}
	for _, c := range cats {
		net += c.net
		tax += c.vat
		total.Subtotals = append(total.Subtotals, taxSubtotal{
			Taxable: money(inv.Currency, c.net), Tax: money(inv.Currency, c.vat), Category: c.category()})
	}
	total.Amount = money(inv.Currency, tax)
	doc.TaxTotal = total
	doc.Totals = monetaryTotal{
		LineExtension: money(inv.Currency, net), TaxExclusive: money(inv.Currency, net),
		TaxInclusive: money(inv.Currency, net+tax), Payable: money(inv.Currency, net+tax)}
	if credit {
		doc.CreditNoteLines = lines
	} else {
		doc.InvoiceLines = lines
	}
	var out bytes.Buffer
	out.WriteString(xml.Header)
	enc := xml.NewEncoder(&out)
	enc.Indent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, fmt.Errorf("ubl: %w", err)
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

func buyerReference(inv invoices.Invoice) string {
	// Peppol asks for a buyer reference or an order reference; the
	// invoice's number serves when the customer gave none.
	if inv.Reference != "" {
		return inv.Reference
	}
	return inv.Number
}

// category is a VAT category of the invoice: its lines at one code kind
// and rate, added up.
type category struct {
	id     string
	rate   int
	reason string
	code   string
	net    int64
	vat    int64
	// charged is the VAT of its lines copied from an order, as charged;
	// typedNet the net of the others, whose VAT is worked out.
	charged  int64
	typedNet int64
}

func (c category) category() taxCategory {
	return taxCategory{ID: c.id, Percent: percent(c.rate), ReasonCode: c.code, Reason: c.reason, Scheme: vatScheme}
}

// categoryOf is the VAT category (UNCL 5305) of a line at code (nil when
// unknown) and rate.
func categoryOf(code *vat.Code, rate int) (id, reasonCode, reason string) {
	key := ""
	if code != nil {
		key = code.Key
	}
	switch {
	case key == "sales_reverse":
		return "AE", "VATEX-EU-AE", "Reverse charge"
	case key == "sales_eu":
		return "K", "VATEX-EU-IC", "Intra-community supply"
	case key == "sales_export":
		return "G", "VATEX-EU-G", "Export outside the EU"
	case key == "sales_exempt":
		return "E", "", "Exempt from VAT"
	case rate > 0:
		return "S", "", ""
	}
	return "Z", "", ""
}

// linesOf writes the invoice's lines and adds them up per VAT category.
// A line's amount is without VAT; when the invoice's prices include VAT,
// each category's VAT is the invoice's own (rounded once per rate, as
// printed) and its lines' amounts are made to add up to the rest. A line
// copied from an order states its net and counts its VAT as charged.
func linesOf(inv invoices.Invoice, codes []vat.Code, sign int64) ([]line, []*category) {
	byID := map[string]*vat.Code{}
	for i := range codes {
		byID[codes[i].ID] = &codes[i]
	}
	vatByRate := map[int]int64{}
	netByRate := map[int]int64{}
	for _, rt := range inv.Totals().ByRate {
		vatByRate[rt.RateBasisPoints], netByRate[rt.RateBasisPoints] = rt.VAT, rt.Net
	}
	var cats []*category
	catOf := map[string]*category{}
	out := make([]line, len(inv.Lines))
	nets := make([]int64, len(inv.Lines))
	lineCat := make([]*category, len(inv.Lines))
	for n, l := range inv.Lines {
		var code *vat.Code
		if l.VATCodeID != nil {
			code = byID[*l.VATCodeID]
		}
		id, reasonCode, reason := categoryOf(code, l.VATRateBasisPoints)
		key := fmt.Sprintf("%s/%d", id, l.VATRateBasisPoints)
		c, ok := catOf[key]
		if !ok {
			c = &category{id: id, rate: l.VATRateBasisPoints, code: reasonCode, reason: reason}
			catOf[key] = c
			cats = append(cats, c)
		}
		lineCat[n] = c
		if l.Copied() {
			nets[n] = *l.NetMinor
			c.net += nets[n]
			c.charged += *l.VATMinor
			continue
		}
		nets[n] = l.Amount()
		if inv.PricesIncludeTax {
			nets[n] -= roundDiv(l.Amount()*int64(l.VATRateBasisPoints), int64(10000+l.VATRateBasisPoints))
		}
		c.net += nets[n]
		c.typedNet += nets[n]
	}
	// The invoice's net per rate is what its VAT was worked out on; the
	// lines of a rate are made to add up to it (prices with VAT round per
	// line here, per rate on the invoice).
	byRateCats := map[int][]*category{}
	for _, c := range cats {
		byRateCats[c.rate] = append(byRateCats[c.rate], c)
	}
	for rate, cs := range byRateCats {
		var sum int64
		for _, c := range cs {
			sum += c.net
		}
		if diff := netByRate[rate] - sum; diff != 0 {
			// Only a typed line moves: a copied one states its charge.
			for n := len(inv.Lines) - 1; n >= 0; n-- {
				if c := lineCat[n]; c.rate == rate && !inv.Lines[n].Copied() {
					nets[n] += diff
					c.net += diff
					c.typedNet += diff
					break
				}
			}
		}
		// Each category's VAT is its share; the last takes what rounding
		// leaves, so they add up to the invoice's VAT at the rate.
		left := vatByRate[rate]
		for i, c := range cs {
			if i == len(cs)-1 {
				c.vat = left
				break
			}
			c.vat = c.charged + roundDiv(c.typedNet*int64(rate), 10000)
			left -= c.vat
		}
	}
	for n, l := range inv.Lines {
		c := lineCat[n]
		qty := sign * l.QuantityMilli
		q := &quantity{Unit: unitCode, Value: milli(qty)}
		price := line{
			ID: fmt.Sprint(n + 1), Invoiced: q,
			Amount: money(inv.Currency, sign*nets[n]),
			Item:   item{Name: itemName(l.Description), Category: taxCategory{ID: c.id, Percent: percent(c.rate), Scheme: vatScheme}},
		}
		unit := l.UnitPriceMinor
		if inv.PricesIncludeTax {
			unit = 0
		}
		if unit != 0 && roundDiv(qty*unit, 1000) == sign*nets[n] {
			price.Price = priceOf{Amount: money(inv.Currency, unit)}
		} else {
			// The price is the line's amount for its whole quantity, so
			// quantity × price adds up exactly.
			base := quantity{Unit: unitCode, Value: milli(qty)}
			amount := sign * nets[n]
			if qty < 0 {
				base.Value, amount = milli(-qty), -amount
			}
			if qty == 0 {
				base.Value = "1"
			}
			price.Price = priceOf{Amount: money(inv.Currency, amount), Base: &base}
		}
		if sign < 0 {
			price.Invoiced, price.Credited = nil, q
		}
		out[n] = price
	}
	for _, c := range cats {
		c.net, c.vat = sign*c.net, sign*c.vat
	}
	return out, cats
}

func itemName(s string) string {
	s = strings.TrimSpace(strings.SplitN(s, "\n", 2)[0])
	if s == "" {
		return "-"
	}
	return s
}

func seller(p settings.CompanyProfile) partyBody {
	name := firstNonEmpty(p.TradingName, p.LegalName)
	b := partyBody{
		Name:    &partyName{Name: name},
		Address: address{Street: strings.TrimSpace(p.Address.Street + " " + p.Address.HouseNumber), City: p.Address.City, Postcode: p.Address.PostalCode, Country: country{Code: firstNonEmpty(p.Address.Country, "NL")}},
		Legal:   legal{Name: firstNonEmpty(p.LegalName, name)},
	}
	if v := compact(p.VATNumber); v != "" {
		b.Tax = &partyTax{CompanyID: v, Scheme: vatScheme}
	}
	if k := strings.TrimSpace(p.ChamberOfCommerce); k != "" {
		b.Legal.CompanyID = &schemeID{Scheme: "0106", Value: k}
		b.Endpoint = &schemeID{Scheme: "0106", Value: k}
	}
	if b.Endpoint == nil && b.Tax != nil {
		b.Endpoint = &schemeID{Scheme: "9944", Value: b.Tax.CompanyID}
	}
	if p.Email != "" || p.Phone != "" {
		b.Contact = &contact{Phone: p.Phone, Email: p.Email}
	}
	return b
}

func buyer(b invoices.BillTo) partyBody {
	street := b.Address1
	out := partyBody{
		Name:    &partyName{Name: b.Name},
		Address: address{Street: street, Additional: b.Address2, City: b.City, Postcode: b.Postcode, Country: country{Code: firstNonEmpty(strings.ToUpper(b.Country), "NL")}},
		Legal:   legal{Name: b.Name},
	}
	if v := compact(b.VATNumber); v != "" {
		out.Tax = &partyTax{CompanyID: v, Scheme: vatScheme}
		out.Endpoint = &schemeID{Scheme: "9944", Value: v}
	}
	if out.Endpoint == nil && b.Email != "" {
		out.Endpoint = &schemeID{Scheme: "EM", Value: b.Email}
	}
	if b.Attention != "" || b.Email != "" {
		out.Contact = &contact{Name: b.Attention, Email: b.Email}
	}
	return out
}

func day(t time.Time) string { return t.Format("2006-01-02") }

func money(currency string, minor int64) amount {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	return amount{Currency: currency, Value: fmt.Sprintf("%s%d.%02d", sign, minor/100, minor%100)}
}

// milli writes thousandths as a decimal: 1500 is "1.5".
func milli(m int64) string {
	sign := ""
	if m < 0 {
		sign, m = "-", -m
	}
	s := fmt.Sprintf("%s%d.%03d", sign, m/1000, m%1000)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// percent writes basis points as a percentage: 2100 is "21", 550 "5.5".
func percent(bp int) string {
	s := fmt.Sprintf("%d.%02d", bp/100, bp%100)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

func compact(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), "")) }

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// isSEPA reports an IBAN of a country in the SEPA area (by its prefix).
func isSEPA(iban string) bool {
	if len(iban) < 2 {
		return false
	}
	switch iban[:2] {
	case "AT", "BE", "BG", "CH", "CY", "CZ", "DE", "DK", "EE", "ES", "FI", "FR", "GB", "GR", "HR", "HU", "IE", "IS", "IT",
		"LI", "LT", "LU", "LV", "MC", "MT", "NL", "NO", "PL", "PT", "RO", "SE", "SI", "SK", "SM":
		return true
	}
	return false
}

// roundDiv divides, rounding half away from zero.
func roundDiv(n, d int64) int64 {
	if (n < 0) != (d < 0) {
		return -((-n + d/2) / d)
	}
	return (n + d/2) / d
}
