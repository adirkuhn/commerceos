package recognize

import (
	"regexp"
	"strings"
)

// amountColumnNames name the columns of an amount table: one that prints
// per row the amount excl. VAT, the VAT and the amount incl. VAT, without a
// quantity or unit price. A heading on two lines ("Bedrag" over "ex. BTW")
// is read as one. Earlier entries win.
var amountColumnNames = []struct {
	role columnRole
	re   *regexp.Regexp
}{
	{colExcl, regexp.MustCompile(`(?i)^(?:bedrag|amount|totaal|total|betrag)\s+(?:ex\.?|excl\.?|exkl\.?|exclusief|excluding)\s*(?:btw|vat|mwst)?$`)},
	{colIncl, regexp.MustCompile(`(?i)^(?:bedrag|amount|totaal|total|betrag)\s+(?:incl\.?|inclusief|including|inkl\.?)\s*(?:btw|vat|mwst)?$`)},
	{colRate, regexp.MustCompile(`(?i)^(?:%\s?(?:btw|vat|mwst)|(?:btw|vat|mwst)\s?%|(?:btw[- ]?)?tarief|vat rate)$`)},
	{colTax, regexp.MustCompile(`(?i)^(?:btw|vat|mwst)(?:[- ]?bedrag)?$`)},
	{colQuantity, regexp.MustCompile(`(?i)^(?:qty|quantity|aantal|aant\.?|menge|anzahl|stuks)$`)},
	{colPrice, regexp.MustCompile(`(?i)^(?:prijs|price|unit price|stuksprijs|eenheidsprijs|einzelpreis|preis)\b`)},
	{colDescription, regexp.MustCompile(`(?i)^(?:omschrijving|description|bezeichnung|beschreibung|artikel|product|produkt|item)$`)},
}

// amountTableTotal is a row of totals at the end of an amount table.
var amountTableTotal = regexp.MustCompile(`(?i)^(?:totaal|totalen|total|totals|subtotaal|subtotal|summe|gesamt)\b`)

// amountTableColumns reads the heading of an amount table at line i: the
// heading row, and the line under it when that one only goes on with its
// column names. It needs a description, an amount excl. VAT and the VAT or
// the amount incl. VAT, and no quantity or price: a table with those is an
// item table. It also gives the last line of the heading.
func amountTableColumns(lines []string, i int) ([]column, int, bool) {
	if len(findAmounts(lines[i])) > 0 {
		return nil, 0, false
	}
	heads := cells(lines[i])
	if len(heads) < 3 {
		return nil, 0, false
	}
	names := make([]string, len(heads))
	for k, c := range heads {
		names[k] = strings.TrimSpace(c.text)
	}
	last := i
	if i+1 < len(lines) && len(findAmounts(lines[i+1])) == 0 {
		if merged, ok := mergeHeading(names, heads, cells(lines[i+1])); ok {
			names, last = merged, i+1
		}
	}
	cols := make([]column, len(heads))
	has := map[columnRole]bool{}
	for k, c := range heads {
		role := colOther
		for _, n := range amountColumnNames {
			if n.re.MatchString(names[k]) {
				role = n.role
				break
			}
		}
		has[role] = true
		cols[k] = column{role: role, start: c.start, end: c.end}
	}
	ok := has[colDescription] && has[colExcl] && (has[colTax] || has[colIncl]) && !has[colQuantity] && !has[colPrice]
	return cols, last, ok
}

// mergeHeading adds the words of a heading's second line to the column
// names they are printed under. Every cell must be under a column.
func mergeHeading(names []string, heads, next []cell) ([]string, bool) {
	if len(next) == 0 {
		return nil, false
	}
	out := append([]string(nil), names...)
	for _, c := range next {
		at := -1
		for k, h := range heads {
			if min(c.end, h.end) > max(c.start, h.start) {
				at = k
				break
			}
		}
		if at < 0 {
			return nil, false
		}
		out[at] += " " + strings.TrimSpace(c.text)
	}
	return out, true
}

// amountRow is what a row of an amount table prints under each column.
type amountRow struct {
	desc                  []string
	excl, tax, incl, rate string
}

func readAmountRow(l string, cols []column) amountRow {
	var r amountRow
	for _, c := range cells(l) {
		switch columnOf(c, cols) {
		case colDescription:
			r.desc = append(r.desc, strings.TrimSpace(c.text))
		case colExcl:
			r.excl += " " + c.text
		case colTax:
			r.tax += " " + c.text
		case colIncl:
			r.incl += " " + c.text
		case colRate:
			r.rate += " " + c.text
		}
	}
	return r
}

// line is the row as an item line, quantity one at its amount excl. VAT,
// when its amounts add up: excl. + VAT = incl., the VAT the rate of the
// amount excl.
func (r amountRow) line(hasRate bool) (Line, bool) {
	desc := strings.Join(strings.Fields(strings.Join(r.desc, " ")), " ")
	excl, okExcl := oneAmount(r.excl)
	tax, okTax := oneAmount(r.tax)
	incl, okIncl := oneAmount(r.incl)
	rate := findRate(r.rate)
	switch {
	case desc == "" || !okExcl || excl == 0 || !okTax && !okIncl || hasRate && rate == "":
		return Line{}, false
	case okTax && okIncl && !near(excl+tax, incl, 1):
		return Line{}, false
	case !okTax:
		tax = incl - excl
	}
	if rate != "" && !taxFits(excl, tax, rate) || rate == "" && !couldBeTax(excl, tax) {
		return Line{}, false
	}
	l := Line{Description: desc, Quantity: sure("1"), Price: sure(excl), Total: sure(excl)}
	if rate != "" {
		l.TaxRate = sure(rate)
	}
	return l, true
}

// oneAmount is the only amount in s.
func oneAmount(s string) (Amount, bool) {
	hits := findAmounts(s)
	if len(hits) != 1 {
		return 0, false
	}
	return hits[0].v, true
}

// readAmountTable reads the item lines of an amount table, such as a rent
// invoice's "Omschrijving … Bedrag ex. BTW … BTW … BTW% … Bedrag incl.
// BTW": each row that adds up is a line, with prices excl. VAT. Rows of only
// zeros are left out; the table ends at its row of totals.
//
// It also tells which lines are the table's rows: words in their
// descriptions, such as "Netto huur", are no totals, and their amounts are
// no VAT summary.
func readAmountTable(lines []string) ([]Line, []bool) {
	for i := range lines {
		cols, last, ok := amountTableColumns(lines, i)
		if !ok {
			continue
		}
		hasRate := false
		for _, c := range cols {
			hasRate = hasRate || c.role == colRate
		}
		table := make([]bool, len(lines))
		if out := readAmountRows(lines, last+1, cols, hasRate, table); len(out) > 0 {
			return out, table
		}
	}
	return nil, make([]bool, len(lines))
}

func readAmountRows(lines []string, from int, cols []column, hasRate bool, table []bool) []Line {
	var out []Line
	blank := 0
	for i := from; i < len(lines); i++ {
		l := lines[i]
		if strings.TrimSpace(l) == "" {
			if blank++; blank >= 3 {
				break
			}
			continue
		}
		blank = 0
		hits := findAmounts(l)
		if len(hits) == 0 {
			continue
		}
		r := readAmountRow(l, cols)
		if amountTableTotal.MatchString(strings.Join(r.desc, " ")) {
			break
		}
		if allZero(hits) {
			table[i] = true
			continue
		}
		if line, ok := r.line(hasRate); ok {
			out = append(out, line)
			table[i] = true
		}
	}
	return out
}

func allZero(hits []amountHit) bool {
	for _, h := range hits {
		if h.v != 0 {
			return false
		}
	}
	return true
}
