package incoming

import (
	"strings"
	"time"
	"unicode"
)

// Reason says why another document may be the same one.
type Reason string

const (
	// SameFile: one of its files has the same bytes.
	SameFile Reason = "same_file"
	// SameReference: same supplier, nearly the same reference.
	SameReference Reason = "same_reference"
	// SameAmount: same supplier and total, dated within a week, unless
	// both have a reference and the references differ.
	SameAmount Reason = "same_amount"
)

// amountWindow is how far apart two documents of the same supplier and
// total may be dated and still look like the same one.
const amountWindow = 7 * 24 * time.Hour

// Duplicate is another document that may be the same as this one.
type Duplicate struct {
	Document Document
	Reasons  []Reason
}

// Duplicates picks, from candidates, the documents that may be the same as
// d, with why. It only warns: nothing is ever refused for it.
func Duplicates(d Document, candidates []Document) []Duplicate {
	var out []Duplicate
	for _, c := range candidates {
		if c.ID == d.ID {
			continue
		}
		if r := reasons(d, c); len(r) > 0 {
			out = append(out, Duplicate{Document: c, Reasons: r})
		}
	}
	return out
}

func reasons(d, c Document) []Reason {
	var out []Reason
	if sharesFile(d, c) {
		out = append(out, SameFile)
	}
	if d.SupplierID == nil || c.SupplierID == nil || *d.SupplierID != *c.SupplierID {
		return out
	}
	if similarReference(d.Reference, c.Reference) {
		out = append(out, SameReference)
	}
	if d.Kind.Payable() && c.Kind.Payable() && len(d.Lines) > 0 && len(c.Lines) > 0 && !numberedApart(d.Reference, c.Reference) &&
		d.Currency == c.Currency && d.Owed() == c.Owed() && datedClose(d.DocumentDate, c.DocumentDate) {
		out = append(out, SameAmount)
	}
	return out
}

// numberedApart says two documents are two because both have a reference
// and the references differ.
func numberedApart(a, b string) bool {
	ka, kb := refKey(a), refKey(b)
	return ka != "" && kb != "" && ka != kb
}

func sharesFile(d, c Document) bool {
	for _, a := range d.Attachments {
		for _, b := range c.Attachments {
			if a.SHA256 != "" && a.SHA256 == b.SHA256 {
				return true
			}
		}
	}
	return false
}

func datedClose(a, b *time.Time) bool {
	if a == nil || b == nil {
		return false
	}
	diff := a.Sub(*b)
	if diff < 0 {
		diff = -diff
	}
	return diff <= amountWindow
}

// similarReference: the same letters and digits, ignoring case, spaces and
// punctuation, or one typo apart when long enough for that to mean much.
func similarReference(a, b string) bool {
	a, b = refKey(a), refKey(b)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	return len([]rune(a)) >= 6 && len([]rune(b)) >= 6 && editDistanceAtMostOne(a, b)
}

func refKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func editDistanceAtMostOne(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if len(x) < len(y) {
		x, y = y, x
	}
	if len(x)-len(y) > 1 {
		return false
	}
	i, j, edits := 0, 0, 0
	for i < len(x) && j < len(y) {
		if x[i] == y[j] {
			i, j = i+1, j+1
			continue
		}
		edits++
		if edits > 1 {
			return false
		}
		if len(x) == len(y) {
			j++
		}
		i++
	}
	return edits+(len(x)-i) <= 1
}
