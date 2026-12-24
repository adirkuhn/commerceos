package incomingread

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/docread"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/recognize"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
)

// proposalInput is what turning a reading into a proposal needs besides
// the reading.
type proposalInput struct {
	kind     incoming.Kind
	docDate  *time.Time
	codes    []vat.Code
	language locale.Locale
	// supplier is the matched supplier, else the document's own; nil when
	// neither.
	supplier *suppliersDomain.Supplier
	// matchedBy is set when the reading matched supplier.
	matchedBy recognize.MatchedBy
	memory    incoming.SupplierMemory
	// aiLines and aiName tell that the AI read the lines and the supplier's
	// name; everything else is from the file's own text (Extraction.Source).
	aiLines, aiName bool
}

// readBy is what read the lines.
func (in proposalInput) readBy(e recognize.Extraction) string {
	if in.aiLines {
		return string(recognize.SourceAI)
	}
	return string(e.Source)
}

// proposal is a reading turned into what the draft should get.
type proposal struct {
	incoming.Proposal
	readSupplier  incoming.ReadSupplier
	readTotal     *int64
	memorySource  string
	linesFromRead bool
}

func mark(c recognize.Confidence) incoming.Mark {
	if c == recognize.Certain {
		return incoming.MarkRead
	}
	return incoming.MarkUnsure
}

// propose maps what was read onto a draft's fields: the supplier matched,
// VAT rates onto the shop's purchase VAT codes, and the supplier's payment
// term, earlier documents and default category where the file says
// nothing.
func propose(e recognize.Extraction, in proposalInput) proposal {
	var p proposal
	p.Origins = map[incoming.Field]incoming.Origin{}
	from := func(f incoming.Field, reason incoming.OriginReason) {
		p.Origins[f] = incoming.Origin{Source: string(e.Source), Reason: reason}
	}
	p.readSupplier = readSupplier(e.Supplier)
	if in.supplier != nil && in.matchedBy != "" && in.matchedBy.Confidence() == recognize.Certain {
		// The shop knows who this is better than a logo or OCR tells.
		p.readSupplier.Name = in.supplier.Name
	}
	if e.TotalInclTax.Found {
		v := int64(e.TotalInclTax.V)
		p.readTotal = &v
	}
	if in.supplier != nil && in.matchedBy != "" {
		p.SupplierID = incoming.Propose(in.supplier.ID, mark(in.matchedBy.Confidence()))
		p.Origins[incoming.FieldSupplier] = supplierOrigin(e, in)
	}
	kind := in.kind
	if read, ok := kindRead(e); ok {
		p.Kind = incoming.Propose(read, mark(e.Kind.Confidence))
		o := incoming.Origin{Source: string(e.Source)}
		if len(e.KindWords) > 0 {
			o.Reason, o.Words = incoming.ReasonWords, e.KindWords
		}
		p.Origins[incoming.FieldKind] = o
		if in.kind.Payable() {
			kind = read
		}
	}
	if e.Reference.Found {
		p.Reference = incoming.Propose(strings.TrimSpace(e.Reference.V), mark(e.Reference.Confidence))
		from(incoming.FieldReference, "")
	}
	date := in.docDate
	if e.Date.Found {
		p.DocumentDate = incoming.Propose(e.Date.V, mark(e.Date.Confidence))
		from(incoming.FieldDocumentDate, "")
		date = &e.Date.V
	}
	switch {
	case e.DueDate.Found:
		p.DueDate = incoming.Propose(e.DueDate.V, mark(e.DueDate.Confidence))
		from(incoming.FieldDueDate, "")
	case date != nil && in.supplier != nil && in.supplier.PaymentTermDays != nil:
		p.DueDate = incoming.Propose(date.AddDate(0, 0, *in.supplier.PaymentTermDays), incoming.MarkMemory)
		p.Origins[incoming.FieldDueDate] = incoming.Origin{Reason: incoming.ReasonPaymentTerm}
	}
	if e.Currency.Found {
		p.Currency = incoming.Propose(strings.ToUpper(e.Currency.V), mark(e.Currency.Confidence))
		from(incoming.FieldCurrency, "")
	}
	inclTax := kind == incoming.Receipt
	if e.PricesInclTax.Found {
		inclTax = e.PricesInclTax.V
		p.PricesIncludeTax = incoming.Propose(inclTax, mark(e.PricesInclTax.Confidence))
		from(incoming.FieldPrices, pricesReasons[e.PricesFrom])
	}
	lines, linesMark, incl, made := readLines(e, in, inclTax, kind == incoming.Receipt)
	if len(lines) > 0 {
		p.linesFromRead = true
		if incl != inclTax || !p.PricesIncludeTax.Set {
			p.PricesIncludeTax = incoming.Propose(incl, linesMark)
			from(incoming.FieldPrices, made)
		}
		p.Origins[incoming.FieldLines] = incoming.Origin{Source: in.readBy(e), Reason: made}
		if p.readTotal != nil && grossOf(lines, incl) != *p.readTotal {
			linesMark = incoming.MarkUnsure
		}
		p.Lines = incoming.Propose(lines, linesMark)
		p.Categories, p.memorySource = fillCategories(&p.Proposal, in)
		p.LineOrigins = lineOrigins(lines, p.Lines.V, in, in.readBy(e))
	}
	return p
}

// kindRead is the kind of document the reading tells, if it tells one a
// document can be: a purchase invoice, a receipt or a credit note.
func kindRead(e recognize.Extraction) (incoming.Kind, bool) {
	if !e.Kind.Found {
		return "", false
	}
	switch e.Kind.V {
	case recognize.KindPurchaseInvoice, recognize.KindReceipt, recognize.KindCreditNote:
		return incoming.Kind(e.Kind.V), true
	}
	return "", false
}

// pricesReasons words why a reading says prices include VAT or not.
var pricesReasons = map[recognize.PricesFrom]incoming.OriginReason{
	recognize.PricesFromTotals:  incoming.ReasonTotals,
	recognize.PricesFromHeader:  incoming.ReasonHeader,
	recognize.PricesFromReceipt: incoming.ReasonReceipt,
}

// supplierOrigin tells by which details the supplier was recognized.
func supplierOrigin(e recognize.Extraction, in proposalInput) incoming.Origin {
	o := incoming.Origin{Source: string(e.Source), Reason: incoming.ReasonSupplierMatch}
	if in.aiName && in.matchedBy == recognize.ByName {
		o.Source = string(recognize.SourceAI)
	}
	for _, by := range docread.MatchedOn(e.Supplier, *in.supplier) {
		o.Matched = append(o.Matched, string(by))
	}
	return o
}

// lineOrigins tells per line what read it, and where the category and VAT
// code came from that the file (read) did not give but filled has.
func lineOrigins(read, filled []incoming.Line, in proposalInput, source string) []incoming.LineOrigin {
	out := make([]incoming.LineOrigin, len(filled))
	for i, l := range filled {
		o := incoming.LineOrigin{Source: source}
		earlier, _ := in.memory.For(l.Description)
		if read[i].VATCodeID == nil && l.VATCodeID != nil {
			o.VAT, o.DocumentID = incoming.FromEarlier, earlier.DocumentID
		}
		if read[i].LedgerAccountID == nil && l.LedgerAccountID != nil {
			o.Category = incoming.FromSupplier
			if earlier.LedgerAccountID != nil {
				o.Category, o.DocumentID = incoming.FromEarlier, earlier.DocumentID
			}
		}
		out[i] = o
	}
	return out
}

// fillCategories gives lines without a category or VAT code those of the
// supplier's earlier documents, then its default category.
func fillCategories(p *incoming.Proposal, in proposalInput) (incoming.Mark, string) {
	lines, from, any := in.memory.Fill(p.Lines.V)
	if in.supplier != nil && in.supplier.DefaultLedgerAccountID != nil {
		for i := range lines {
			if lines[i].LedgerAccountID == nil {
				id := *in.supplier.DefaultLedgerAccountID
				lines[i].LedgerAccountID, any = &id, true
			}
		}
	}
	p.Lines.V = lines
	if !any {
		return "", ""
	}
	return incoming.MarkMemory, from
}

// readLines is the document's lines as read; without them one line per
// VAT rate of the VAT summary (incl. VAT on a receipt, else excl.), when
// it makes the total read; without that one line of the total incl. VAT.
// The reason is set for lines made of the VAT summary.
func readLines(e recognize.Extraction, in proposalInput, inclTax, receipt bool) ([]incoming.Line, incoming.Mark, bool, incoming.OriginReason) {
	sure := e.TotalInclTax.Found && e.TotalInclTax.Confidence == recognize.Certain
	reverse := map[string]bool{}
	for _, v := range e.VAT {
		reverse[v.Rate] = reverse[v.Rate] || v.ReverseCharge
	}
	if len(e.Lines) > 0 {
		out := make([]incoming.Line, 0, len(e.Lines))
		m := incoming.MarkRead
		for _, l := range e.Lines {
			qty := quantityMilli(l.Quantity.V)
			if !l.Quantity.Found || qty == 0 {
				qty = 1000
			}
			// The unit price in ten-thousandths: as read, or the total over
			// the quantity to 4 decimals, so that the amount is the total.
			var unit int64
			switch {
			case l.Price.Found:
				unit = l.UnitPriceE4()
			case l.Total.Found:
				unit = roundDiv(int64(l.Total.V)*100_000, qty)
			default:
				continue
			}
			if l.Price.Found && l.Price.Confidence != recognize.Certain || !l.Price.Found && l.Total.Confidence != recognize.Certain ||
				!l.TaxRate.Found || l.TaxRate.Confidence != recognize.Certain {
				m = incoming.MarkUnsure
			}
			line := incoming.Line{Description: lineDescription(l.Description, in.language), QuantityMilli: qty}
			line.SetUnitPriceE4(unit)
			if l.TaxRate.Found {
				setCode(&line, rateBasisPoints(l.TaxRate.V), reverse[l.TaxRate.V], in.codes)
			}
			out = append(out, line)
		}
		if len(out) > 0 {
			return out, m, inclTax, ""
		}
	}
	if len(e.VAT) > 0 && receipt && !slices.ContainsFunc(e.VAT, func(v recognize.VAT) bool { return v.ReverseCharge }) {
		out, m := receiptLines(e, in)
		return out, m, true, incoming.ReasonVATSummary
	}
	if len(e.VAT) > 0 && summaryMakesTotals(e) {
		out := make([]incoming.Line, 0, len(e.VAT))
		for _, v := range e.VAT {
			line := incoming.Line{Description: defaultDescription(in.language), QuantityMilli: 1000, UnitPriceMinor: int64(v.Taxable)}
			setCode(&line, rateBasisPoints(v.Rate), v.ReverseCharge, in.codes)
			out = append(out, line)
		}
		m := incoming.MarkUnsure
		if sure {
			m = incoming.MarkRead
		}
		return out, m, false, incoming.ReasonVATSummary
	}
	if e.TotalInclTax.Found {
		return []incoming.Line{{Description: defaultDescription(in.language), QuantityMilli: 1000, UnitPriceMinor: int64(e.TotalInclTax.V)}}, incoming.MarkUnsure, true, ""
	}
	return nil, "", inclTax, ""
}

// summaryMakesTotals tells whether the VAT summary makes the totals read:
// its amounts plus VAT the total incl. VAT, its amounts the total excl. A
// summary far from them is no reading of the lines, such as a row of an
// item table taken for it.
func summaryMakesTotals(e recognize.Extraction) bool {
	var taxable, tax recognize.Amount
	for _, v := range e.VAT {
		taxable += v.Taxable
		tax += v.Tax
	}
	off := func(a, b recognize.Amount) bool { return a-b > 1 || b-a > 1 }
	return !(e.TotalInclTax.Found && off(taxable+tax, e.TotalInclTax.V) || e.TotalExclTax.Found && off(taxable, e.TotalExclTax.V))
}

// receiptLines are a receipt's amounts incl. VAT, one line per VAT rate. What
// the rates leave of the total has no VAT, such as a deposit: a line of its
// own, unsure as it is not read but worked out.
func receiptLines(e recognize.Extraction, in proposalInput) ([]incoming.Line, incoming.Mark) {
	add := func(out []incoming.Line, rate string, gross recognize.Amount) []incoming.Line {
		line := incoming.Line{Description: defaultDescription(in.language), QuantityMilli: 1000, UnitPriceMinor: int64(gross)}
		setCode(&line, rateBasisPoints(rate), false, in.codes)
		return append(out, line)
	}
	var (
		out []incoming.Line
		sum recognize.Amount
	)
	for _, v := range e.VAT {
		out = add(out, v.Rate, v.Taxable+v.Tax)
		sum += v.Taxable + v.Tax
	}
	m := incoming.MarkUnsure
	if e.TotalInclTax.Found && e.TotalInclTax.Confidence == recognize.Certain && vatAddsUp(e.VAT) {
		m = incoming.MarkRead
		if rest := e.TotalInclTax.V - sum; rest > 1 {
			out, m = add(out, "0", rest), incoming.MarkUnsure
		}
	}
	return out, m
}

// vatAddsUp tells whether every VAT amount is its rate of what it is over.
func vatAddsUp(vats []recognize.VAT) bool {
	return !slices.ContainsFunc(vats, func(v recognize.VAT) bool { return !v.AddsUp() })
}

// setCode gives a line the shop's purchase VAT code of a rate: a reverse
// charge one when the VAT is reverse-charged, else the default, else the
// standard one of the rate.
func setCode(l *incoming.Line, rate int, reverse bool, codes []vat.Code) {
	if rate < 0 {
		return
	}
	var best *vat.Code
	score := func(c vat.Code) int {
		s := 0
		if strings.Contains(c.Key, "reverse") == reverse {
			s += 4
		}
		if c.IsDefault {
			s += 2
		}
		if c.Key == "purchase_high" || c.Key == "purchase_low" || c.Key == "purchase_none" {
			s++
		}
		return s
	}
	for i, c := range codes {
		if c.Kind != vat.Purchase || !c.Active || c.RateBasisPoints != rate {
			continue
		}
		if best == nil || score(c) > score(*best) || score(c) == score(*best) && c.Position < best.Position {
			best = &codes[i]
		}
	}
	if best != nil {
		id := best.ID
		l.VATCodeID, l.VATRateBasisPoints = &id, best.RateBasisPoints
		l.SelfAssessed = vatreturn.SelfAssessed(best.Boxes)
	}
}

func rateBasisPoints(s string) int {
	f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", "."), 64)
	if err != nil {
		return -1
	}
	return int(math.Round(f * 100))
}

func quantityMilli(s string) int64 {
	f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", "."), 64)
	if err != nil {
		return 0
	}
	return int64(math.Round(f * 1000))
}

// grossOf is what lines come to incl. VAT, as a document works it out.
func grossOf(lines []incoming.Line, inclTax bool) int64 {
	return incoming.Document{Lines: lines, PricesIncludeTax: inclTax}.Totals().Gross
}

func lineDescription(s string, lang locale.Locale) string {
	if s = strings.TrimSpace(s); s != "" {
		return s
	}
	return defaultDescription(lang)
}

// defaultDescription names a line the file gave no words for, in the
// shop's language.
func defaultDescription(lang locale.Locale) string {
	switch lang {
	case locale.Dutch:
		return "Inkoop"
	case locale.Portuguese:
		return "Compra"
	}
	return "Purchase"
}

func readSupplier(s recognize.Supplier) incoming.ReadSupplier {
	return incoming.ReadSupplier{
		Name: s.Name, VATNumber: s.VATNumber, KVK: s.KVK, IBAN: s.IBAN, Email: s.Email, Website: s.Website,
		Address1: s.Address1, Zipcode: s.Zipcode, City: s.City, Country: s.Country, Phone: s.Phone,
	}
}

// roundDiv is n / d rounded half away from zero.
func roundDiv(n, d int64) int64 {
	if d < 0 {
		n, d = -n, -d
	}
	if n < 0 {
		return -((-n + d/2) / d)
	}
	return (n + d/2) / d
}
