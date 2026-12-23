package recognize

// headerPrices tells whether the item heading says its prices include VAT:
// the first item heading line, or the line under it when that one goes on
// with the column names ("Bedrag" over "excl. BTW"). A second line that
// names both, one column excl. and one incl. VAT, tells nothing.
func headerPrices(lines []string) (incl, ok bool) {
	for i, l := range lines {
		if !itemHeader.MatchString(l) || len(findAmounts(l)) > 0 {
			continue
		}
		if v, ok := pricesWords(l); ok {
			return v, true
		}
		if i+1 < len(lines) && len(findAmounts(lines[i+1])) == 0 {
			next := lines[i+1]
			if inclMarker.MatchString(next) && exclWords.MatchString(next) {
				return false, false
			}
			return pricesWords(next)
		}
		return false, false
	}
	return false, false
}

// pricesWords tells whether a heading line marks amounts incl. or excl. VAT.
func pricesWords(l string) (incl, ok bool) {
	switch {
	case inclMarker.MatchString(l):
		return true, true
	case exclWords.MatchString(l) || htWord.MatchString(l):
		return false, true
	}
	return false, false
}

// exclOfRow is the amount excl. VAT of a totals row that prints it with the
// VAT and the amount incl. VAT ("Totalen  1.049,00  220,29  1.269,29"),
// when they add up.
func exclOfRow(amounts []Amount) (Amount, bool) {
	n := len(amounts)
	if n < 3 {
		return 0, false
	}
	excl, tax, incl := amounts[n-3], amounts[n-2], amounts[n-1]
	if excl == 0 || tax == 0 || !near(excl+tax, incl, 1) || !couldBeTax(excl, tax) || abs(tax) >= abs(excl) {
		return 0, false
	}
	return excl, true
}
