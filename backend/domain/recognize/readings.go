package recognize

import "time"

// ReadReadings reads a document of which there are several texts: the
// text layer or the OCR reading the service thought best first, then other
// OCR readings of the same file. Each is read; the one the rules make most
// of is taken (a tie keeps the earlier), then checked against the others
// (agreeAcross), as OCR misreads differently with each engine and mode.
func ReadReadings(texts []string, today time.Time, self Self) Extraction {
	if len(texts) == 0 {
		return Extraction{Source: SourceText}
	}
	parsed := make([]Extraction, len(texts))
	best := 0
	for i, text := range texts {
		parsed[i] = ParseTextFor(text, today, self)
		if score(parsed[i]) > score(parsed[best]) {
			best = i
		}
	}
	e := agreeAcross(parsed[best], texts, parsed, today)
	e.Text = texts[best]
	return e
}

// score is how much the rules read from a document, the values that make
// it bookable weighing most.
func score(e Extraction) int {
	n := 0
	if e.Good() {
		n += 100
	}
	for _, c := range []struct {
		found bool
		conf  Confidence
	}{
		{e.TotalInclTax.Found, e.TotalInclTax.Confidence}, {e.Date.Found, e.Date.Confidence},
		{e.Reference.Found, e.Reference.Confidence}, {e.TotalExclTax.Found, e.TotalExclTax.Confidence},
		{e.DueDate.Found, e.DueDate.Confidence}, {e.Currency.Found, e.Currency.Confidence},
	} {
		switch {
		case c.found && c.conf == Certain:
			n += 10
		case c.found:
			n += 3
		}
	}
	if e.Supplier.Name != "" {
		n += 5
	}
	if len(e.VAT) > 0 {
		n += 5
	}
	return n + min(len(e.Lines), 10) + min(addingUp(e.Lines), 10)
}

// addingUp counts the lines read sure of their quantity, price and total,
// the quantity times the price making the total: of two readings that read
// as many lines, the one OCR misread less.
func addingUp(lines []Line) int {
	n := 0
	for _, l := range lines {
		if l.Quantity.Found && l.Quantity.Confidence == Certain && l.Price.Found && l.Price.Confidence == Certain &&
			l.Total.Confidence == Certain && qtyFits(l.Quantity.V, l.Price.V, l.Total.V) {
			n++
		}
	}
	return n
}
