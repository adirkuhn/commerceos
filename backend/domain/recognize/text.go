package recognize

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ParseText reads a document from its text: the text layer of a digital PDF
// or what OCR read from a scan. It sets Source to SourceText; a caller that
// ran OCR sets SourceOCR. Values the rules are not sure of are Uncertain;
// today bounds plausible dates. It reads as if for anyone; ParseTextFor
// reads for an administration.
//
// Lines are kept only when their totals add up to the document's total incl.
// or excl. VAT; otherwise none are returned and the integrator books one line
// per VAT rate from the VAT summary. Lines of a column table that come
// close to it are kept too, uncertain.
func ParseText(text string, today time.Time) Extraction {
	return ParseTextFor(text, today, Self{})
}

// ParseTextFor reads a document as ParseText does, for the administration
// whose own company is self: what the document prints of self, such as the
// buyer's name and address at the top of an invoice, is never taken for
// the supplier.
func ParseTextFor(text string, today time.Time, self Self) Extraction {
	lines := prepare(text)
	columns, table := readColumnRows(lines)
	amounts, amountRows := readAmountTable(lines)
	// The rest of the document, without the rows of a column or amount
	// table: what is printed on them, such as lot dates or "Netto huur", is
	// not about the document.
	rest := withoutTable(withoutTable(lines, table), amountRows)
	e := Extraction{Source: SourceText}

	e.Supplier, e.SupplierFound = readSupplierFor(rest, self)
	e.Reference = readReference(rest)
	e.Date, e.DueDate = readDates(rest, today)
	e.Currency = readCurrency(rest)
	e.PaymentReference = readPaymentReference(rest)

	kinds := classify(rest)
	t := readTotals(rest, kinds)
	// The ways to read the item lines, the most structured first.
	rows := []rowSet{
		{lines: amounts},
		{lines: readTable(lines, kinds)},
		{lines: columns, roughly: true},
		{lines: oneCopy(columns), roughly: true}, // a document printed in copies
		{read: func() []Line { return readLines(lines, kinds) }},
	}
	kind, words := readKind(rest, e.DueDate.Found, t.paid)
	if credit := creditNoteWords(rest); len(credit) > 0 {
		kind, words = sure(KindCreditNote), credit
	}
	e.Kind, e.KindWords = kind, words
	reconcile(&e, t, rows, kind.V, rest)
	if kind.V == KindCreditNote {
		asPrinted(&e)
	}
	return e
}

var ocrNumber = regexp.MustCompile(`[0-9OoIl|][0-9OoIl|.,:\-/]*[0-9OoIl|]`)

// ocrFive is a 5 read as S in an amount standing alone: "S.00".
var ocrFive = regexp.MustCompile(`(^|[\s€])S([.,]\d{2})(\s|$)`)
var ocrWord = regexp.MustCompile(`\b[A-Za-z][A-Za-z01]*[A-Za-z]\b|\b[A-Za-z]{2,}[a-z]1\b`)

// prepare splits text into lines and repairs common OCR confusions: O for 0
// and l or I for 1 inside numbers, S for 5 in an amount, 0 and 1 inside
// words.
func prepare(text string) []string {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", "    ", " ", " ", " ", " ",
		" ", " ", " ", " ", "–", "-", "—", "-", "−", "-", "’", "'").Replace(text)
	lines := dedent(strings.Split(text, "\n"))
	for i, l := range lines {
		lines[i] = strings.TrimRight(joinSplitDecimals(fixOCR(l)), " ")
	}
	return lines
}

// dedent leaves out the left margin of each page: the spaces every line of
// it starts with. A page starts at a form feed, which is dropped. Columns
// stay where they are relative to each other, and a wide margin does not
// slow down reading every line.
func dedent(lines []string) []string {
	start := 0
	for i := range lines {
		if strings.HasPrefix(lines[i], "\f") {
			trimMargin(lines[start:i])
			lines[i] = strings.TrimLeft(lines[i], "\f")
			start = i
		}
	}
	trimMargin(lines[start:])
	return lines
}

// trimMargin removes the spaces all non-blank lines of a page start with.
func trimMargin(page []string) {
	margin := -1
	for _, l := range page {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if n := len(l) - len(strings.TrimLeft(l, " ")); margin < 0 || n < margin {
			margin = n
		}
	}
	if margin <= 0 {
		return
	}
	for i, l := range page {
		if len(l) >= margin {
			page[i] = l[margin:]
		} else {
			page[i] = ""
		}
	}
}

func fixOCR(l string) string {
	l = ocrFive.ReplaceAllString(l, "${1}5$2$3")
	locs := ocrNumber.FindAllStringIndex(l, -1)
	if len(locs) > 0 {
		b := []byte(l)
		for _, loc := range locs {
			m := l[loc[0]:loc[1]]
			if !strings.ContainsAny(m, "0123456789") {
				continue
			}
			if !isDigit(m[0]) && loc[0] > 0 && isLetter(l[loc[0]-1]) {
				continue
			}
			if loc[1] < len(l) && isLetter(l[loc[1]]) && !isDigit(m[len(m)-1]) {
				continue
			}
			for k := loc[0]; k < loc[1]; k++ {
				switch b[k] {
				case 'O', 'o':
					b[k] = '0'
				case 'I', 'l', '|':
					b[k] = '1'
				}
			}
		}
		l = string(b)
	}
	return ocrWord.ReplaceAllStringFunc(l, func(w string) string {
		if !strings.ContainsAny(w, "01") {
			return w
		}
		upper, lower := 0, 0
		for i := range len(w) {
			switch {
			case w[i] >= 'A' && w[i] <= 'Z':
				upper++
			case w[i] >= 'a' && w[i] <= 'z':
				lower++
			}
		}
		if upper+lower < 4 {
			return w
		}
		zero, one := "o", "l"
		if upper > lower {
			zero, one = "O", "I"
		}
		return strings.NewReplacer("0", zero, "1", one).Replace(w)
	})
}

func isLetter(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }

// --- line classification ---

type lineKind int

const (
	lineOther lineKind = iota
	lineIncl
	lineExcl
	lineVAT
	linePaid
)

var (
	vatWord      = regexp.MustCompile(`(?i)\b(?:btw|b[il]w|b\.t\.w\.?|vat|mwst|ust|umsatzsteuer|mehrwertsteuer|iva|tva|tax|moms|igic|impostos?)\b`)
	reverseWords = regexp.MustCompile(`(?i)verlegd|reverse[ -]charge|autoliquidation|steuerschuldnerschaft|inversi[oó]n del sujeto pasivo|autoliquida[cç][aã]o|reverse charged`)
	// exemptEUWords mark a supply exempt in the seller's country because the
	// buyer accounts for the VAT: an intra-community supply.
	exemptEUWords = regexp.MustCompile(`(?i)verlegd|reverse[ -]charge|autoliquida|steuerschuldnerschaft|inversi[oó]n del sujeto pasivo|intra-?communautaire|intra-?community|intracomunit[aá]ri|innergemeinschaftlich|isento artigo 14|artigo 14\.?º? do civa|art(?:\.|icle|ikel)? ?138|art(?:\.|igo)? ?25 (?:de la )?ley|exenta art|vat exempt intra`)
	exclWords     = regexp.MustCompile(`(?i)\b(?:subtotaal|subtotal|sub-total|sub total|sub\. total|incid[eê]ncia|excl\.?|exclusief|excluding|exkl\.?|ex\.? btw|netto|nettobetrag|net amount|net total|total net|total ht|montant ht|hors taxes|base imponible|zwischensumme|sous-total|il[ií]quido|total l[ií]quido|sem iva|total excl)`)
	inclMarker    = regexp.MustCompile(`(?i)\b(?:incl\.?|inclusief|including|inkl\.?|ttc)\b`)
	inclStrong    = regexp.MustCompile(`(?i)totaal incl|total incl|totaalbedrag|totaal te betalen|te betalen|amount due|total due|balance due|grand total|gesamtbetrag|rechnungsbetrag|zu zahlen|zahlbetrag|endbetrag|total a pagar|total ttc|net [aà] payer|importe total|total factura|eindtotaal|te voldoen|invoice total|total amount|totale`)
	inclWeak      = regexp.MustCompile(`(?i)\b(?:totaal|total|summe|gesamt|totale)\b`)
	paidWords     = regexp.MustCompile(`(?i)\b(?:pin|pinnen|pinbetaling|betaald|contant|cash|maestro|v ?pay|visa|mastercard|amex|card|kaart|contactloos|paid|bezahlt|ec-karte|girocard)\b`)
	itemHeader    = regexp.MustCompile(`(?i)\b(?:omschrijving|description|artikel|art\.?nr|item|items|bezeichnung|beschreibung|descri[cç][aã]o|descripci[oó]n|d[ée]signation|product|produkt|aantal|qty|quantity|menge|qtd|qté)\b`)
	htWord        = regexp.MustCompile(`\bHT\b`)
	// vatOver is a VAT summary line's "9% x 37,58", "9% over 37,58".
	vatOver      = regexp.MustCompile(`(?i)\d\s?%\s?(?:x|×|\*|over|op|van|of|on|sur|auf)\s?\d`)
	vatTableHead = regexp.MustCompile(`(?i)\b(?:btw|b[i1l]w|vat|mwst|iva|tva|tarief|rate|netto|bruto)\b`) // "BIW": BTW as OCR reads it
)

// classify tells what each line with amounts is: a total, a VAT line, a
// payment, or something else (an item line).
func classify(lines []string) []lineKind {
	kinds := make([]lineKind, len(lines))
	vatTableUntil := -1
	// totalAbove: the line before is a total's label on its own
	// ("Totaal"), so this line's amount is that total ("4 Artikelen 89,77").
	totalAbove := false
	for i, l := range lines {
		amounts := findAmounts(l)
		left, right := besideColumn(l)
		// A line right under an item heading goes on with its column names
		// ("ex. BTW … incl. BTW"): it opens no VAT summary.
		underHeading := i > 0 && itemHeader.MatchString(lines[i-1]) && len(findAmounts(lines[i-1])) == 0
		if vatTableHead.MatchString(left) && !itemHeader.MatchString(left) && !underHeading && len(findAmounts(left)) == 0 && (len(amounts) == 0 || right != "") {
			vatTableUntil = i + 4
		}
		if len(amounts) == 0 {
			totalAbove = isTotalLabel(l)
			continue
		}
		if isItemCountLine(l) {
			kinds[i], totalAbove = lineIncl, false
			continue
		}
		if totalAbove {
			totalAbove = false
			if !vatWord.MatchString(l) && !exclWords.MatchString(l) {
				kinds[i] = lineIncl
				continue
			}
		}
		if right != "" {
			l = right // the amounts belong to the label beside the other column
		}
		hasVAT, hasRate := vatWord.MatchString(l), findRate(l) != ""
		incl, excl := inclStrong.MatchString(l) || inclWeak.MatchString(l), exclWords.MatchString(l)
		switch {
		case hasVAT && hasRate && (incl || excl) && len(amounts) == 1 && (inclMarker.MatchString(l) || excl):
			if excl {
				kinds[i] = lineExcl
			} else {
				kinds[i] = lineIncl
			}
		case hasVAT && hasRate:
			kinds[i] = lineVAT
		case excl:
			kinds[i] = lineExcl
		case incl && hasVAT && !inclMarker.MatchString(l):
			kinds[i] = lineVAT
		case incl:
			kinds[i] = lineIncl
		case hasVAT || reverseWords.MatchString(l):
			kinds[i] = lineVAT
		case paidWords.MatchString(l):
			kinds[i] = linePaid
		case (i <= vatTableUntil || vatOver.MatchString(l)) && hasRate && len(amounts) >= 2:
			if _, _, ok := taxPair(findRate(l), unsigned(amountValues(amounts))); ok {
				kinds[i] = lineVAT
			}
		}
	}
	return kinds
}

// itemCount is a till receipt's count of items before its total: "4
// Artikelen 89,77", "Aantal artikelen: 4 12,00".
var itemCount = regexp.MustCompile(`(?i)^\W*(?:\d{1,4}\s+(?:artikel(?:en)?|items?|stuks|articles?|artigos?|art[ií]culos?)|aantal artikelen\s*:?\s*\d{1,4})\b`)

// isItemCountLine reports a line with a till receipt's item count and one
// amount, the total; OCR reads it cleanly where it mangles the "Totaal"
// above it.
func isItemCountLine(l string) bool {
	return itemCount.MatchString(strings.TrimSpace(l)) && len(findAmounts(l)) == 1
}

// maxTaxBP is more than any VAT rate there is (27% is the highest), in
// basis points of the taxable amount.
const maxTaxBP = 3000

// couldBeTax reports whether tax could be VAT on taxable at some rate. A
// tax that only fits another rate than the one printed beside it is kept,
// as is one of several rates together.
func couldBeTax(taxable, tax Amount) bool {
	if taxable == 0 {
		return true
	}
	return int64(abs(tax))*10000 <= int64(abs(taxable))*maxTaxBP
}

// isTotalLabel reports a line that is only a total's label, as a till
// receipt prints "Totaal" above the line with the amount.
func isTotalLabel(l string) bool {
	l = strings.TrimSpace(strings.Trim(strings.TrimSpace(l), ":"))
	if l == "" || len(strings.Fields(l)) > 3 || exclWords.MatchString(l) || vatWord.MatchString(l) || itemHeader.MatchString(l) {
		return false
	}
	return inclStrong.MatchString(l) || inclWeak.MatchString(l)
}

// wideGap is how many spaces set two columns of text apart on a line.
const wideGap = 8

// besideColumn splits a line printed in two columns, a column of words
// without amounts on the left and a label with its amount on the right
// ("Valor Incid.  IVA  Imposto      Mercadoria / Serviço:  1 276,02 EUR"):
// it returns the left column and the right one. Otherwise left is the line
// and right is empty.
func besideColumn(l string) (left, right string) {
	cols := wideGapRe.Split(strings.TrimSpace(l), -1)
	k := slices.IndexFunc(cols, func(c string) bool { return len(findAmounts(c)) > 0 })
	if k < 0 {
		return l, ""
	}
	if !hasWords(cols[k][:findAmounts(cols[k])[0].start]) {
		k-- // the amount's label is the column before it
	}
	if k < 1 || !hasWords(cols[k]) || !startsWithLetter(cols[k]) {
		return l, ""
	}
	return strings.Join(cols[:k], "  "), strings.Join(cols[k:], "  ")
}

var wideGapRe = regexp.MustCompile(` {` + strconv.Itoa(wideGap) + `,}`)

// startsWithLetter tells whether s starts with a letter, as a label does.
func startsWithLetter(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r)
}

// hasWords tells whether s has letters besides a currency code.
func hasWords(s string) bool {
	return strings.ContainsFunc(currencyCode.ReplaceAllString(s, ""), isLetterRune)
}

var currencyCode = regexp.MustCompile(`\b(?:EUR|USD|GBP|CHF)\b`)

// unsigned are amounts without their signs.
func unsigned(amounts []Amount) []Amount {
	out := make([]Amount, len(amounts))
	for i, a := range amounts {
		out[i] = abs(a)
	}
	return out
}

// mixedSigns tells whether some amounts are negative and others not.
func mixedSigns(amounts []Amount) bool {
	neg, pos := false, false
	for _, a := range amounts {
		neg, pos = neg || a < 0, pos || a > 0
	}
	return neg && pos
}

func amountValues(hits []amountHit) []Amount {
	out := make([]Amount, len(hits))
	for i, h := range hits {
		out[i] = h.v
	}
	return out
}

// --- totals ---

type candidate struct {
	v     Amount
	score int
}

type vatEntry struct {
	rate       string
	taxable    Amount
	tax        Amount
	hasTaxable bool
	checked    bool
	// gross is the amount incl. VAT a VAT summary table prints next to
	// the taxable amount and the tax ("21% 30,00 6,30 36,30").
	gross    Amount
	hasGross bool
}

type totals struct {
	incl, excl []candidate
	vat        []vatEntry
	paid       []Amount
}

func readTotals(lines []string, kinds []lineKind) totals {
	var t totals
	for i, l := range lines {
		amounts := findAmounts(l)
		if len(amounts) == 0 {
			continue
		}
		last := amounts[len(amounts)-1].v
		switch kinds[i] {
		case lineIncl:
			score := 2
			if inclStrong.MatchString(l) || inclMarker.MatchString(l) {
				score = 3
			}
			t.incl = append(t.incl, candidate{last, score})
			if excl, ok := exclOfRow(amountValues(amounts)); ok {
				t.excl = append(t.excl, candidate{excl, 2})
			}
		case lineExcl:
			t.excl = append(t.excl, candidate{last, 2})
		case linePaid:
			t.paid = append(t.paid, last)
		case lineVAT:
			t.vat = addVAT(t.vat, vatLine(l, amountValues(amounts)))
		}
	}
	t.vat = dropVATTotal(t.vat)
	return t
}

// dropVATTotal leaves out a VAT line without a rate ("Total IVA 18,42")
// that is the sum of the VAT of the rates printed elsewhere.
func dropVATTotal(vat []vatEntry) []vatEntry {
	var rated Amount
	at := -1
	for i, v := range vat {
		switch {
		case v.rate != "":
			rated += v.tax
		case !v.hasTaxable:
			at = i
		}
	}
	if at < 0 || len(vat) < 2 || rated != vat[at].tax {
		return vat
	}
	return append(append([]vatEntry(nil), vat[:at]...), vat[at+1:]...)
}

func vatLine(l string, amounts []Amount) vatEntry {
	rate := findRate(l)
	if _, _, ok := taxPair(rate, amounts); !ok && mixedSigns(amounts) {
		// "BTW 9% x 37,58 - 3,38": the dash before the VAT is no sign.
		amounts = unsigned(amounts)
	}
	if rate == "" && reverseWords.MatchString(l) {
		rate = "0"
	}
	if rate != "" && len(amounts) >= 2 {
		if taxable, tax, ok := taxPair(rate, amounts); ok {
			v := vatEntry{rate: rate, taxable: taxable, tax: tax, hasTaxable: true, checked: true}
			v.gross, v.hasGross = grossOf(taxable, tax, amounts)
			return v
		}
		return vatEntry{rate: rate, taxable: amounts[0], tax: amounts[len(amounts)-1], hasTaxable: true}
	}
	a := amounts[len(amounts)-1]
	if rate == "0" && a != 0 {
		return vatEntry{rate: rate, taxable: a, hasTaxable: true, checked: true}
	}
	return vatEntry{rate: rate, tax: a}
}

// addVAT keeps one entry per rate, the one that says the most.
func addVAT(list []vatEntry, v vatEntry) []vatEntry {
	for i, old := range list {
		if old.rate == v.rate {
			if !old.hasTaxable && v.hasTaxable || !old.hasGross && v.hasGross && v.checked {
				list[i] = v
			}
			return list
		}
	}
	return append(list, v)
}

// grossOf finds, among the amounts of a VAT line, the amount incl. VAT:
// taxable + tax.
func grossOf(taxable, tax Amount, amounts []Amount) (Amount, bool) {
	for _, a := range amounts {
		if a != taxable && a != tax && near(a, taxable+tax, 1) {
			return a, true
		}
	}
	return 0, false
}

// tableTotal is the total incl. VAT of a VAT summary table that prints the
// amount incl. VAT of every rate, when each row adds up (net + VAT = gross).
func tableTotal(vat []vatEntry) (incl, excl Amount, ok bool) {
	for _, v := range vat {
		if !v.hasGross || !v.checked || !near(v.taxable+v.tax, v.gross, 1) {
			return 0, 0, false
		}
		incl += v.gross
		excl += v.taxable
	}
	return incl, excl, len(vat) > 0
}

// best is the strongest candidate, the largest of equally strong ones.
func best(cands []candidate) (candidate, bool) {
	var b candidate
	found := false
	for _, c := range cands {
		if !found || c.score > b.score || c.score == b.score && abs(c.v) > abs(b.v) {
			b, found = c, true
		}
	}
	return b, found
}

// reconcile picks the totals that agree with each other (excl + VAT = incl)
// and marks them certain; a lone best guess stays uncertain.
func reconcile(e *Extraction, t totals, rows []rowSet, kind Kind, lines []string) {
	vatSum, taxableSum, allTaxable := Amount(0), Amount(0), len(t.vat) > 0
	for _, v := range t.vat {
		vatSum += v.tax
		taxableSum += v.taxable
		allTaxable = allTaxable && v.hasTaxable
	}
	single := len(t.vat) == 1 && !t.vat[0].hasTaxable
	var incl, excl Value[Amount]
	sorted := sortCandidates(t.incl)

	if len(t.vat) > 0 {
	search:
		for _, ic := range sorted {
			for _, ec := range t.excl {
				if near(ec.v+vatSum, ic.v, 2) && ec.v != ic.v || near(ec.v+vatSum, ic.v, 2) && vatSum == 0 {
					incl, excl = sure(ic.v), sure(ec.v)
					if single {
						t.vat[0].taxable, t.vat[0].hasTaxable = ec.v, true
					}
					break search
				}
			}
			if allTaxable && near(taxableSum+vatSum, ic.v, 2) {
				incl, excl = sure(ic.v), sure(taxableSum)
				break
			}
			if single && t.vat[0].rate != "" && taxFits(ic.v-vatSum, vatSum, t.vat[0].rate) {
				incl, excl = sure(ic.v), sure(ic.v-vatSum)
				t.vat[0].taxable, t.vat[0].hasTaxable = ic.v-vatSum, true
				break
			}
		}
		if gross, net, ok := tableTotal(t.vat); ok && !incl.Found {
			// The VAT summary table adds up on its own. It is sure unless a
			// total printed elsewhere disagrees.
			incl, excl = sure(gross), sure(net)
			if len(t.incl) > 0 {
				incl.Confidence, excl.Confidence = Uncertain, Uncertain
			}
		}
		if !incl.Found && len(t.incl) == 0 {
			for _, ec := range t.excl {
				if allTaxable && near(ec.v, taxableSum, 2) || single && taxFits(ec.v, vatSum, t.vat[0].rate) {
					incl, excl = sure(ec.v+vatSum), sure(ec.v)
					if single {
						t.vat[0].taxable, t.vat[0].hasTaxable = ec.v, true
					}
					break
				}
			}
		}
	} else if len(t.excl) > 0 && len(sorted) > 0 {
	guess:
		for _, ic := range sorted {
			for _, ec := range t.excl {
				if ic.v == ec.v || abs(ic.v) < abs(ec.v) {
					continue
				}
				for _, r := range commonRates {
					if r != "0" && taxFits(ec.v, ic.v-ec.v, r) {
						incl, excl = sure(ic.v), sure(ec.v)
						t.vat = []vatEntry{{rate: r, taxable: ec.v, tax: ic.v - ec.v, hasTaxable: true, checked: true}}
						break guess
					}
				}
			}
		}
	}

	if !incl.Found {
		if c, ok := best(t.incl); ok {
			incl = unsure(c.v)
			for _, p := range t.paid {
				if p == c.v {
					incl.Confidence = Certain
				}
			}
		}
		if c, ok := best(t.excl); ok && (!incl.Found || abs(c.v) < abs(incl.V) || vatSum == 0) {
			excl = unsure(c.v)
		} else if incl.Found && len(t.vat) > 0 {
			excl = unsure(incl.V - vatSum)
		}
	}
	if !incl.Found && len(t.paid) > 0 {
		incl = unsure(t.paid[0])
	}

	var pricesIncl Value[bool]
	e.Lines, pricesIncl = pickLines(rows, &incl, excl, kind == KindReceipt)
	if !e.PricesInclTax.Found {
		e.PricesInclTax = pricesIncl
		switch {
		case pricesIncl.Confidence == Certain:
			e.PricesFrom = PricesFromTotals
		case kind == KindReceipt && pricesIncl.V:
			e.PricesFrom = PricesFromReceipt
		}
	}
	if pricesIncl.Confidence != Certain {
		if inclHead, ok := headerPrices(lines); ok {
			e.PricesInclTax, e.PricesFrom = sure(inclHead), PricesFromHeader
		}
	}

	// VAT entries: fill what the lines and the totals tell.
	if len(t.vat) == 1 && !t.vat[0].hasTaxable && incl.Found && pricesIncl.V {
		// Deposits have no VAT, so they are not in the amount it is over.
		v := &t.vat[0]
		if d := depositSum(e.Lines); d != 0 && taxFits(incl.V-d-v.tax, v.tax, v.rate) {
			v.taxable, v.hasTaxable = incl.V-d-v.tax, true
		}
	}
	for i := range t.vat {
		v := &t.vat[i]
		if !v.hasTaxable && len(t.vat) == 1 && excl.Found {
			v.taxable, v.hasTaxable = excl.V, true
		}
		if v.rate == "" && v.hasTaxable && v.taxable != 0 {
			for _, r := range commonRates {
				if taxFits(v.taxable, v.tax, r) {
					v.rate = r
					break
				}
			}
		}
		if v.rate == "" {
			continue
		}
		if v.hasTaxable && !couldBeTax(v.taxable, v.tax) {
			continue // a torn summary line: no VAT rate gives that much tax
		}
		e.VAT = append(e.VAT, VAT{Rate: v.rate, Taxable: v.taxable, Tax: v.tax})
	}
	if len(e.VAT) == 0 && incl.Found && excl.Found && incl.V == excl.V && incl.Confidence == Certain {
		e.VAT = []VAT{{Rate: "0", Taxable: excl.V}}
	}
	if mentions(lines, exemptEUWords) {
		for i := range e.VAT {
			e.VAT[i].ReverseCharge = e.VAT[i].Tax == 0
		}
	}
	e.Lines, e.VAT = assignRates(e.Lines, e.VAT)
	e.TotalInclTax, e.TotalExclTax = incl, excl
}

func sortCandidates(c []candidate) []candidate {
	out := append([]candidate(nil), c...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].score > out[j-1].score; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

var creditWords = regexp.MustCompile(`(?i)credit ?nota|credit note|creditfactuur|gutschrift|nota de cr[eé]dito|\bavoir\b|factura rectificativa|rechnungskorrektur|stornorechnung`)

// creditNoteWords are the first words that tell a credit note, as
// printed; none on another document.
func creditNoteWords(lines []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range lines {
		for _, m := range creditWords.FindAllString(l, -1) {
			if key := strings.ToLower(m); !seen[key] && len(out) < maxKindWords {
				seen[key] = true
				out = append(out, m)
			}
		}
	}
	return out
}

// asPrinted keeps a credit note's amounts as a credit note is typed in:
// positive. One printed with negative amounts is turned around; the books
// reverse them, not the reading.
func asPrinted(e *Extraction) {
	if !e.TotalInclTax.Found || e.TotalInclTax.V >= 0 {
		return
	}
	e.TotalInclTax.V = -e.TotalInclTax.V
	e.TotalExclTax.V = -e.TotalExclTax.V
	for i := range e.VAT {
		e.VAT[i].Taxable, e.VAT[i].Tax = -e.VAT[i].Taxable, -e.VAT[i].Tax
	}
	for i := range e.Lines {
		e.Lines[i].Price.V = -e.Lines[i].Price.V
		e.Lines[i].PriceE4 = -e.Lines[i].PriceE4
		e.Lines[i].Total.V = -e.Lines[i].Total.V
	}
}

// --- kind ---

var (
	invoiceWords = regexp.MustCompile(`(?i)factuurnummer|factuurdatum|factuur|invoice number|invoice date|invoice|rechnungsnummer|rechnung|fatura|facture|factura|credit ?nota|credit note|gutschrift|vervaldatum|due date|betalingstermijn|payment terms|zahlbar|vencimento|[ée]ch[ée]ance|vencimiento|encomenda|condi[cç][aã]o de pagamento|nota de cr[eé]dito`)
	receiptWords = regexp.MustCompile(`(?i)kassabon|kassenbon|\bkassa\b|bonnummer|\bbonnr|\bbon\b|\bpin\b|pinnen|pinbetaling|contactloos|terminal|transactie|autorisatiecode|wisselgeld|kassier|merchant|\btafel\b|\breceipt\b|\bticket\b|\bbeleg\b|\brecibo\b|tal[aã]o|btw-overzicht|\btarief\b|bedankt|tot ziens|thank you for your (?:visit|purchase)|ticket de caisse`)
)

// maxKindWords is how many of the words that told the kind are kept.
const maxKindWords = 3

// readKind tells a purchase invoice from a till receipt by the words used,
// and gives the first of those words.
func readKind(lines []string, hasDue bool, paid []Amount) (Value[Kind], []string) {
	inv, rec := map[string]bool{}, map[string]bool{}
	var invWords, recWords []string
	note := func(seen map[string]bool, words *[]string, w string) {
		if key := strings.ToLower(w); !seen[key] {
			seen[key] = true
			if len(*words) < maxKindWords {
				*words = append(*words, w)
			}
		}
	}
	for _, l := range lines {
		for _, m := range invoiceWords.FindAllString(l, -1) {
			note(inv, &invWords, m)
		}
		for _, m := range receiptWords.FindAllString(l, -1) {
			note(rec, &recWords, m)
		}
	}
	invScore, recScore := len(inv), len(rec)
	if hasDue {
		invScore += 2
	}
	if len(paid) > 0 {
		recScore++
	}
	k, words := KindPurchaseInvoice, invWords
	switch {
	case invScore == 0 && recScore == 0:
		return Value[Kind]{}, nil
	case invScore < recScore:
		k, words = KindReceipt, recWords
	}
	if diff := invScore - recScore; diff >= 2 || diff <= -2 {
		return sure(k), words
	}
	return unsure(k), words
}

// --- reference ---

var (
	refLabels  = regexp.MustCompile(`(?i)factuurnummer|factuurnr\.?|factuur ?nr\.?|factuur ?nummer|creditnotanummer|creditnota ?nr\.?|creditnota ?nummer|invoice number|invoice no\.?|invoice nr\.?|invoice #|invoice id|inv\.? ?no\.?|rechnungsnummer|rechnungs-?nr\.?|rechnung nr\.?|gutschriftsnummer|n\.?[ºo°] ?(?:da )?fatura|fatura n\.?[ºo°]|n[uú]mero de factura|factura n\.?[ºo°]|n[uú]mero da fatura|num[ée]ro de facture|facture n[°ºo]\.?|bonnummer|bonnr\.?|bon ?nr\.?|receipt number|receipt no\.?|receipt #|credit note number|credit note no\.?|documentnummer|document number|kassabon ?nr\.?|confirma[cç][aã]o de encomenda|nota de encomenda|encomenda n\.?[ºo°]|fatura-recibo(?: n\.?[ºo°])?|nota de cr[eé]dito(?: n\.?[ºo°])?`)
	refGeneric = regexp.MustCompile(`(?i)\b(?:factuur|invoice|rechnung|fatura|facture|factura|creditnota|bon|encomenda)\b`)
	refToken   = regexp.MustCompile(`^\s*[:#.]?\s*(?:(?i:nr|no|n[°º])\.?)?\s*[:#.]?\s*((?:[A-Z]{1,5} )?[A-Z0-9][A-Za-z0-9\-/._]*)`)
	tokenRe    = regexp.MustCompile(`\S+`)
	// pageCounter is a "Folha Nº 1 de 1" or "Page 1 of 2" line: its
	// number is no reference, even printed under a reference's label.
	pageCounter = regexp.MustCompile(`(?i)\b(?:folha|p[aá]gina|page|seite|pagina|blad)\b\s*(?:n\.?[ºo°]\.?)?\s*\d+\s*(?:de|of|von|van|/)\s*\d+`)
	// ptDocumentNumber is the number of a Portuguese certified document
	// (type, series, number: "FT EX1/0099", "NC EX1/0012"), printed next
	// to its ATCUD code.
	ptDocumentNumber = regexp.MustCompile(`\b((?:FT|FR|FS|NC|ND) [A-Z0-9]{1,12}/\d{1,10})\b`)
)

// readReference reads the invoice or receipt number after its label, on the
// same line or in the same column on the next line.
func readReference(lines []string) Value[string] {
	var generic Value[string]
	for i, l := range lines {
		for _, m := range refLabels.FindAllStringIndex(l, -1) {
			if tok := refAfter(l[m[1]:]); tok != "" {
				return sure(tok)
			}
			if j := nextNonEmpty(lines, i); j >= 0 && !pageCounter.MatchString(lines[j]) {
				for _, t := range tokenRe.FindAllStringIndex(lines[j], -1) {
					// Under the label: starting near it, or within it when
					// the label and value are right-aligned.
					if absInt(t[0]-m[0]) <= 3 || t[0] >= m[0] && t[0] < m[1] {
						if tok := refAfter(lines[j][t[0]:]); tok != "" {
							return sure(tok)
						}
					}
				}
			}
		}
		if m := ptDocumentNumber.FindStringSubmatch(l); m != nil && strings.Contains(l, "ATCUD") {
			return sure(m[1])
		}
		if !generic.Found {
			for _, m := range refGeneric.FindAllStringIndex(l, -1) {
				if tok := refAfter(l[m[1]:]); tok != "" {
					generic = unsure(tok)
					break
				}
			}
		}
	}
	return generic
}

func refAfter(s string) string {
	m := refToken.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	tok := strings.TrimRight(m[1], ".,;:/-")
	if !strings.ContainsAny(tok, "0123456789") || len(findDates(tok)) > 0 || len(tok) > 40 {
		return ""
	}
	return tok
}

// --- payment reference and currency ---

var (
	kenmerkLabel = regexp.MustCompile(`(?i)betalingskenmerk|betaalkenmerk|kenmerk|payment reference|betalingsreferentie|betaalreferentie|o\.v\.v\.|onder vermelding`)
	kenmerkRe    = regexp.MustCompile(`\b(\d{4}[ .]?\d{4}[ .]?\d{4}[ .]?\d{4})\b`)
	rfRe         = regexp.MustCompile(`\bRF\d{2}(?:\s?[A-Z0-9]{1,4}){1,6}`)
)

// readPaymentReference reads a Dutch betalingskenmerk or an RF creditor
// reference; it is certain when its check digits are right.
func readPaymentReference(lines []string) Value[string] {
	for _, l := range lines {
		if !kenmerkLabel.MatchString(l) {
			continue
		}
		if m := kenmerkRe.FindStringSubmatch(l); m != nil {
			n := stripSeparators(m[1])
			if ValidBetalingskenmerk(n) {
				return sure(n)
			}
			return unsure(n)
		}
	}
	for _, l := range lines {
		for _, m := range rfRe.FindAllString(l, -1) {
			n := strings.ToUpper(stripSeparators(m))
			for k := len(n); k >= 5; k-- {
				if ValidRF(n[:k]) {
					return sure(n[:k])
				}
			}
		}
	}
	return Value[string]{}
}

var currencies = []struct {
	code string
	re   *regexp.Regexp
}{
	{"EUR", regexp.MustCompile(`€|\bEUR\b`)},
	{"USD", regexp.MustCompile(`\$|\bUSD\b`)},
	{"GBP", regexp.MustCompile(`£|\bGBP\b`)},
	{"CHF", regexp.MustCompile(`\bCHF\b`)},
	{"SEK", regexp.MustCompile(`\bSEK\b`)},
	{"DKK", regexp.MustCompile(`\bDKK\b`)},
	{"NOK", regexp.MustCompile(`\bNOK\b`)},
	{"PLN", regexp.MustCompile(`\bPLN\b|\bzł`)},
	{"CZK", regexp.MustCompile(`\bCZK\b|\bKč`)},
	{"HUF", regexp.MustCompile(`\bHUF\b`)},
	{"JPY", regexp.MustCompile(`\bJPY\b|¥`)},
	{"CAD", regexp.MustCompile(`\bCAD\b`)},
	{"AUD", regexp.MustCompile(`\bAUD\b`)},
}

// readCurrency takes the currency mentioned most; without any it is EUR,
// uncertain.
func readCurrency(lines []string) Value[string] {
	text := strings.Join(lines, "\n")
	bestCode, bestCount := "", 0
	for _, c := range currencies {
		if n := len(c.re.FindAllStringIndex(text, -1)); n > bestCount {
			bestCode, bestCount = c.code, n
		}
	}
	if bestCode == "" {
		return unsure("EUR")
	}
	return sure(bestCode)
}

// mentions tells whether any line matches re.
func mentions(lines []string, re *regexp.Regexp) bool {
	for _, l := range lines {
		if re.MatchString(l) {
			return true
		}
	}
	return false
}
