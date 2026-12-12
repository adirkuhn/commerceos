package recognize

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	trailingQty = regexp.MustCompile(`^(.*?\S)\s+(\d{1,5}(?:[.,]\d{1,3})?)\s*(?:x|×|st\.?|stk\.?|pcs)?$`)
	leadingQty  = regexp.MustCompile(`^(\d{1,3}(?:[.,]\d{1,3})?)\s*(?:x|×|st\.?|stk\.?)?\s+(\p{L}.*)$`)
	articleCode = regexp.MustCompile(`^\d{4,}\s+`)
	position    = regexp.MustCompile(`^\d{1,3}\.?\s+(\p{L}.*)$`)
	currencyTok = regexp.MustCompile(`(?:EUR|USD|GBP|CHF|€|\$|£)\s*$`)
	// quantityFirst is an item header whose first column is the quantity.
	quantityFirst = regexp.MustCompile(`(?i)^\W*(?:aant|aantal|qty|quantity|menge|qtd|qté)\b`)
	// brokenPrice is a unit price at the end of a description whose
	// separator and a digit OCR lost: "3 9" of 3,99.
	brokenPrice = regexp.MustCompile(`^(.*\S)\s+(\d{1,3}) (\d{1,2})$`)
	columnGap   = regexp.MustCompile(`^[\s€$£x×@*%0-9.,]*$`)
)

// readLines reads the item lines: lines with amounts after the item header
// (if any) and before the first total, VAT or payment line.
func readLines(lines []string, kinds []lineKind) []Line {
	start, qtyFirst := 0, false
	for i, l := range lines {
		if kinds[i] != lineOther {
			break
		}
		if itemHeader.MatchString(l) && len(findAmounts(l)) == 0 {
			start, qtyFirst = i+1, quantityFirst.MatchString(l)
			break
		}
	}
	end := start
	for end < len(lines) && kinds[end] == lineOther {
		end++
	}
	qtyFirst = qtyFirst || slices.ContainsFunc(lines[start:end], startsWithQuantity)
	var out []Line
	for i := start; i < end; i++ {
		hits := findAmounts(lines[i])
		if len(hits) == 0 || len(FindIBANs(lines[i])) > 0 {
			continue
		}
		if discountSummary(lines[i], hits) || oldPriceNote.MatchString(lines[i]) {
			continue
		}
		prev := ""
		if i > start && len(findAmounts(lines[i-1])) == 0 {
			prev = strings.Join(strings.Fields(lines[i-1]), " ")
		}
		if l, ok := promoLine(prev, lines[i], hits, qtyFirst); ok {
			out = append(out, l)
			continue
		}
		if l, ok := itemLine(lines[i], hits, prev, qtyFirst); ok {
			out = append(out, l)
		}
	}
	return out
}

// startsWithQuantity tells whether the number a line starts with is proven
// to be its quantity: times the price it makes the total. One is no proof,
// any line may be the first.
func startsWithQuantity(s string) bool {
	hits := findAmounts(s)
	if len(hits) == 0 {
		return false
	}
	m := leadingQty.FindStringSubmatch(strings.TrimSpace(currencyTok.ReplaceAllString(s[:hits[0].start], "")))
	if m == nil || normalizeQuantity(m[1]) == "1" {
		return false
	}
	total := hits[len(hits)-1].v
	if len(hits) > 1 {
		return qtyFits(m[1], hits[0].v, total)
	}
	b := brokenPrice.FindStringSubmatch(m[2])
	q, err := ParseAmount(strings.ReplaceAll(m[1], ",", "."))
	return b != nil && err == nil && q > 0 && leftOf(b[2]+b[3], Amount(divRound(int64(total)*100, int64(q))))
}

// itemLine reads "description [qty] [price] [rate%] total"; with qtyFirst
// the number a line starts with is its quantity, even one read wrong.
func itemLine(s string, hits []amountHit, prev string, qtyFirst bool) (Line, bool) {
	var l Line
	if r := findRate(s); r != "" {
		l.TaxRate = sure(r)
	}
	last := hits[len(hits)-1]
	total := last.v
	pre := strings.TrimSpace(currencyTok.ReplaceAllString(s[:hits[0].start], ""))
	if !strings.ContainsFunc(pre, isLetterRune) {
		// "42,17 l x 1,999 EUR/l  84,30" under "Pomp 4 Euro 95": the
		// description is the line above.
		if prev == "" {
			return Line{}, false
		}
		pre = prev
		hits = hits[len(hits)-1:]
	}

	// Amounts inside the description ("4 uur à € 85,00) € 340,00"): only the
	// last one is the line's.
	column := true
	for k := 0; k+1 < len(hits); k++ {
		gap := currencyTok.ReplaceAllString(s[hits[k].end:hits[k+1].start], "")
		if !columnGap.MatchString(gap) {
			column = false
		}
	}
	if !column {
		pre = strings.TrimSpace(currencyTok.ReplaceAllString(s[:last.start], ""))
		hits = hits[len(hits)-1:]
	}
	qty, desc := "", pre
	switch {
	case len(hits) >= 2:
		price := hits[0].v
		if m := trailingQty.FindStringSubmatch(pre); m != nil && qtyFits(m[2], price, total) {
			qty, desc = m[2], m[1]
			if m := position.FindStringSubmatch(desc); m != nil {
				desc = m[1]
			}
		} else if m := leadingQty.FindStringSubmatch(pre); m != nil && qtyFits(m[1], price, total) {
			qty, desc = m[1], m[2]
		}
		if qty == "" {
			if price == total {
				qty = "1"
			} else if price != 0 && total%price == 0 && total/price > 0 {
				qty = strconv.FormatInt(int64(total/price), 10)
				l.Quantity = unsure(qty)
				if m := leadingQty.FindStringSubmatch(pre); m != nil && qtyFirst {
					desc = m[2]
				} else if qtyFirst {
					desc = dropLostQuantity(desc)
				}
			} else if q, d, p, ok := columnQuantity(pre, total, qtyFirst); ok {
				qty, desc = q, d
				l.Price = unsure(p)
			} else {
				qty, price = "1", total
				l.Price = unsure(price)
			}
		}
		if !l.Price.Found {
			l.Price = sure(price)
		}
	default:
		if m := leadingQty.FindStringSubmatch(pre); m != nil {
			qty, desc = m[1], m[2]
		} else {
			qty = "1"
		}
		q, _ := ParseAmount(strings.ReplaceAll(qty, ",", "."))
		if q <= 0 {
			q, qty = 100, "1"
		}
		price := Amount(divRound(int64(total)*100, int64(q)))
		l.Price = sure(price)
		if Amount(divRound(int64(price)*int64(q), 100)) != total {
			l.Price.Confidence = Uncertain
		} else if m := brokenPrice.FindStringSubmatch(desc); m != nil && leftOf(m[2]+m[3], price) {
			desc = m[1]
		}
	}
	desc = articleCode.ReplaceAllString(desc, "")
	l.Description = strings.Join(strings.Fields(strings.TrimRight(desc, " :-")), " ")
	if !l.Quantity.Found {
		l.Quantity = sure(normalizeQuantity(qty))
	}
	l.Total = sure(total)
	return l, l.Description != ""
}

// columnQuantity reads the number a line starts with as its quantity when
// the item header says the first column is the quantity (qtyFirst), though
// times the price printed it does not make the total: the price is misread
// ("4 WATER 4,06 16,00"), and the one the quantity and total make is taken.
func columnQuantity(pre string, total Amount, qtyFirst bool) (qty, desc string, price Amount, ok bool) {
	m := leadingQty.FindStringSubmatch(pre)
	if !qtyFirst || m == nil {
		return "", "", 0, false
	}
	q, err := ParseAmount(strings.ReplaceAll(m[1], ",", "."))
	if err != nil || q <= 0 {
		return "", "", 0, false
	}
	price = Amount(divRound(int64(total)*100, int64(q)))
	if !qtyFits(m[1], price, total) {
		return "", "", 0, false
	}
	return m[1], m[2], price, true
}

// dropLostQuantity takes off what OCR made of a quantity it could not read
// from the start of a description in the quantity column: a word of one
// character, or of two with one that is no letter ("é", "[o"). Words with a
// digit, or of two letters ("XL"), stay.
func dropLostQuantity(desc string) string {
	first, rest, ok := strings.Cut(strings.TrimSpace(desc), " ")
	if !ok || !strings.ContainsFunc(rest, isLetterRune) || strings.ContainsFunc(first, func(r rune) bool { return r >= '0' && r <= '9' }) {
		return desc
	}
	runes := []rune(first)
	switch {
	case len(runes) == 1, len(runes) == 2 && !(isLetterRune(runes[0]) && isLetterRune(runes[1])):
		return strings.TrimSpace(rest)
	}
	return desc
}

// leftOf tells whether digits are what OCR left of price's: some of them,
// in order, from the first.
func leftOf(digits string, price Amount) bool {
	all := strconv.FormatInt(int64(price), 10)
	if digits[0] != all[0] {
		return false
	}
	for _, c := range []byte(digits) {
		i := strings.IndexByte(all, c)
		if i < 0 {
			return false
		}
		all = all[i+1:]
	}
	return true
}

// qtyFits tells whether qty × price = total (to the cent).
func qtyFits(qty string, price, total Amount) bool {
	q, err := ParseAmount(strings.ReplaceAll(qty, ",", "."))
	if err != nil || q <= 0 {
		return false
	}
	return near(Amount(divRound(int64(q)*int64(price), 100)), total, 1)
}

var (
	// promoNote is a price note printed under an item without an amount:
	// "Van 6.48 voor 5,00 25,00" (was 6.48, now 5.00), "2 voor 3,00 3,00",
	// "Korting 0,50 4,49".
	promoNote = regexp.MustCompile(`(?i)^\s*(?:(?:van|was|statt|de)\s+\d+[.,]\d{2}\s+(?:voor|now|nu|f[üu]r|por|pour)\s+(\d+[.,]\d{2})|\d+\s*(?:voor|for|f[üu]r|pour|por)\s+\d+[.,]\d{2}|(?:actie)?korting|actie|aanbieding|promo(?:tie|tion)?|rabatt|aktion|desconto|remise)\b`)
	// oldPriceNote is such a note whose new price OCR lost: "Van 6,48
	// voor". The old price is no item.
	oldPriceNote = regexp.MustCompile(`(?i)^\s*(?:van|was|statt|de)\s+\d+[.,]\d{2}\s+(?:voor|now|nu|f[üu]r|por|pour)\W*$`)
	// discountWords are a receipt's summary of the discounts already in
	// the line prices: "Actiekorting 7,40", "Uw voordeel 7,40".
	discountWords = regexp.MustCompile(`(?i)^\s*(?:totale?\s+|uw\s+|je\s+)?(?:actie)?(?:korting(?:en)?|voordeel|bespaard|besparing)(?:\s+totaal)?\s*:?\s*$|^\s*(?:u|je)\s+(?:heeft|hebt)\s+.*bespaard`)
)

// discountSummary tells whether a line sums up the discounts given, as a
// positive amount: they are already in the lines' prices.
func discountSummary(s string, hits []amountHit) bool {
	return len(hits) == 1 && hits[0].v > 0 && discountWords.MatchString(s[:hits[0].start])
}

// promoLine reads an item whose amount is printed on a price note under it
// (note): its description and leading quantity are the item's, its total
// the note's last amount and its price the note's new price when the
// quantity times it makes the total. Without a quantity read, the total
// over the new price is the quantity, and with a quantity column (qtyFirst)
// what OCR made of the quantity is no part of the description.
func promoLine(item, note string, hits []amountHit, qtyFirst bool) (Line, bool) {
	m := promoNote.FindStringSubmatch(note)
	if item == "" || m == nil || !strings.ContainsFunc(item, isLetterRune) || itemHeader.MatchString(item) {
		return Line{}, false
	}
	qty, desc, read := "1", item, false
	if q := leadingQty.FindStringSubmatch(item); q != nil {
		qty, desc, read = q[1], q[2], true
	}
	total := hits[len(hits)-1].v
	l := Line{Description: desc, Quantity: sure(normalizeQuantity(qty)), Total: sure(total)}
	if m[1] != "" {
		if p, err := ParseAmount(strings.ReplaceAll(m[1], ",", ".")); err == nil && qtyFits(qty, p, total) {
			l.Price = sure(p)
			return l, true
		} else if err == nil && !read && p > 0 && total%p == 0 && total/p > 1 {
			l.Quantity = unsure(strconv.FormatInt(int64(total/p), 10))
			l.Price = sure(p)
			if qtyFirst {
				l.Description = dropLostQuantity(desc)
			}
			return l, true
		}
	}
	if q, err := ParseAmount(strings.ReplaceAll(qty, ",", ".")); err == nil && q > 0 {
		if p := Amount(divRound(int64(total)*100, int64(q))); qtyFits(qty, p, total) {
			l.Price = sure(p)
		}
	}
	return l, true
}

func isLetterRune(r rune) bool {
	return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r > 127 && r != '€' && r != '£'
}
