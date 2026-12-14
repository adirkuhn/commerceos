package incoming

import (
	"context"
	"strings"
	"unicode"
)

// Remembered is the category and VAT code a supplier's lines were booked
// with, and the document they were last booked on.
type Remembered struct {
	LedgerAccountID *string
	VATCodeID       *string
	DocumentID      string
}

// MemoryEntry is one thing learnt from a booked document: for a line
// description (DescriptionKey), or "" for what the supplier's documents of
// the kind usually get.
type MemoryEntry struct {
	SupplierID     string
	Kind           Kind
	DescriptionKey string
	Remembered
}

// SupplierMemory is what a supplier's earlier documents of a kind were
// booked with.
type SupplierMemory struct {
	Usual *Remembered
	Lines map[string]Remembered
}

// Empty reports a supplier with nothing learnt yet.
func (m SupplierMemory) Empty() bool { return m.Usual == nil && len(m.Lines) == 0 }

// For is what a line described so was booked with: the same description
// before, else what the supplier's documents usually get.
func (m SupplierMemory) For(description string) (Remembered, bool) {
	if r, ok := m.Lines[DescriptionKey(description)]; ok {
		return r, true
	}
	if m.Usual != nil {
		return *m.Usual, true
	}
	return Remembered{}, false
}

// Fill sets the category and VAT code of lines that have none from the
// memory; it reports whether it set any, and the document they came from.
func (m SupplierMemory) Fill(lines []Line) ([]Line, string, bool) {
	out := make([]Line, len(lines))
	from, any := "", false
	for i, l := range lines {
		if r, ok := m.For(l.Description); ok {
			if l.LedgerAccountID == nil && r.LedgerAccountID != nil {
				l.LedgerAccountID, any, from = r.LedgerAccountID, true, r.DocumentID
			}
			if l.VATCodeID == nil && r.VATCodeID != nil {
				l.VATCodeID, any, from = r.VATCodeID, true, r.DocumentID
			}
		}
		out[i] = l
	}
	return out, from, any
}

// Lessons is what a booked purchase invoice or receipt teaches about its
// supplier: each line's category and VAT code by its description, and as
// the usual one the category of the largest share of the amount.
func (d Document) Lessons() []MemoryEntry {
	if d.Status != Booked || !d.Kind.Payable() || d.SupplierID == nil || len(d.Lines) == 0 {
		return nil
	}
	entry := func(key string, l Line) MemoryEntry {
		return MemoryEntry{SupplierID: *d.SupplierID, Kind: d.Kind.MemoryKind(), DescriptionKey: key,
			Remembered: Remembered{LedgerAccountID: l.LedgerAccountID, VATCodeID: l.VATCodeID, DocumentID: d.ID}}
	}
	var out []MemoryEntry
	seen := map[string]bool{}
	weight := map[string]int64{}
	var usual *Line
	for i, l := range d.Lines {
		if l.LedgerAccountID == nil && l.VATCodeID == nil {
			continue
		}
		if key := DescriptionKey(l.Description); key != "" && !seen[key] {
			seen[key] = true
			out = append(out, entry(key, l))
		}
		k := ""
		if l.LedgerAccountID != nil {
			k = *l.LedgerAccountID
		}
		weight[k] += abs(l.Amount())
		if usual == nil || weight[k] > weightOf(weight, usual) {
			usual = &d.Lines[i]
		}
	}
	if usual != nil {
		out = append(out, entry("", *usual))
	}
	return out
}

func weightOf(w map[string]int64, l *Line) int64 {
	if l.LedgerAccountID == nil {
		return w[""]
	}
	return w[*l.LedgerAccountID]
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// maxDescriptionKey bounds a remembered description.
const maxDescriptionKey = 120

// DescriptionKey is a line description as remembered: lower case words,
// without numbers and punctuation, so "Diesel 42,1 L 12-03" and "diesel
// 38,0 l 14-04" are the same line.
func DescriptionKey(s string) string {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
	var kept []string
	for _, w := range words {
		if len([]rune(w)) > 1 {
			kept = append(kept, w)
		}
	}
	return truncate(strings.Join(kept, " "), maxDescriptionKey)
}

// MemoryRepository stores what booked documents taught about suppliers.
type MemoryRepository interface {
	// Remember stores entries, replacing what was learnt before for the
	// same supplier, kind and description.
	Remember(ctx context.Context, entries []MemoryEntry) error
	Memory(ctx context.Context, supplierID string, kind Kind) (SupplierMemory, error)
}
