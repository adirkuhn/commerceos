package incoming

import (
	"path"
	"strings"
	"time"
	"unicode"
)

// Reason says why another document may be the same one.
type Reason string

const (
	// SameFile: its main file has the same bytes and what is read on
	// the two does not disagree (see mainFiles, valuesAgree).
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

// Shared is how many documents hold each file, by sha256.
type Shared map[string]int

// boilerplateFrom is how many documents hold a file that is not the
// document itself but what a supplier attaches to every mail: its logo,
// its signature, its terms. On two other documents besides one, it is
// (see mainFiles).
const boilerplateFrom = 3

// Duplicates picks, from candidates, the documents that may be the same as
// d, with why. shared counts the documents holding each of their files
// (nil: none is boilerplate). It only warns: nothing is ever refused for it.
func Duplicates(d Document, candidates []Document, shared Shared) []Duplicate {
	var out []Duplicate
	for _, c := range candidates {
		if c.ID == d.ID {
			continue
		}
		if r := reasons(d, c, shared); len(r) > 0 {
			out = append(out, Duplicate{Document: c, Reasons: r})
		}
	}
	return out
}

func reasons(d, c Document, shared Shared) []Reason {
	var out []Reason
	if sharesFile(d, c, shared) && valuesAgree(d, c) {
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

func sharesFile(d, c Document, shared Shared) bool {
	mine := mainFiles(d.Attachments, shared)
	for f := range mainFiles(c.Attachments, shared) {
		if mine[f] {
			return true
		}
	}
	return false
}

// mainFiles are the hashes of the files that are the document itself
// (the invoice PDF, its XML, its scan): not one on two or more other
// documents too (boilerplate, see Shared), unless every file of it is
// (the same invoice stored three times), nor an image beside a PDF or XML
// (a logo, a signature).
func mainFiles(files []Attachment, shared Shared) map[string]bool {
	own := make([]Attachment, 0, len(files))
	for _, a := range files {
		if a.SHA256 != "" && shared[a.SHA256] < boilerplateFrom {
			own = append(own, a)
		}
	}
	if len(own) == 0 {
		for _, a := range files {
			if a.SHA256 != "" {
				own = append(own, a)
			}
		}
	}
	hasDoc := false
	for _, a := range own {
		hasDoc = hasDoc || (isDocFile(a) && !isImage(a))
	}
	out := map[string]bool{}
	for _, a := range own {
		if !hasDoc || !isImage(a) {
			out[a.SHA256] = true
		}
	}
	return out
}

func fileExt(a Attachment) string { return strings.ToLower(path.Ext(a.FileName)) }

func isImage(a Attachment) bool {
	if strings.HasPrefix(strings.ToLower(a.ContentType), "image/") {
		return true
	}
	switch fileExt(a) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".heic", ".tif", ".tiff", ".bmp":
		return true
	}
	return false
}

// isDocFile: a PDF or an XML (an e-invoice).
func isDocFile(a Attachment) bool {
	ct := strings.ToLower(a.ContentType)
	if strings.Contains(ct, "pdf") || strings.Contains(ct, "xml") {
		return true
	}
	switch fileExt(a) {
	case ".pdf", ".xml":
		return true
	}
	return false
}

// hasTotal says the document's total is known: a payable one with lines.
func hasTotal(d Document) bool { return d.Kind.Payable() && len(d.Lines) > 0 }

// totalRead: a total is known and not a draft's empty line.
func totalRead(d Document) bool { return hasTotal(d) && d.Owed() != 0 }

// valuesAgree says nothing read on the two documents tells them apart:
// what one has not read yet cannot disagree. Two suppliers, two totals or
// two references are two documents; without both references, two dates
// further apart than amountWindow are too.
func valuesAgree(a, b Document) bool {
	if a.SupplierID != nil && b.SupplierID != nil && *a.SupplierID != *b.SupplierID {
		return false
	}
	if totalRead(a) && totalRead(b) && (a.Currency != b.Currency || a.Owed() != b.Owed()) {
		return false
	}
	if refKey(a.Reference) != "" && refKey(b.Reference) != "" {
		return similarReference(a.Reference, b.Reference)
	}
	return a.DocumentDate == nil || b.DocumentDate == nil || datedClose(a.DocumentDate, b.DocumentDate)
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
