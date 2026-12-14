package incoming

import (
	"slices"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// ErrNoLineChoice: the draft's reading has no other lines to choose.
var ErrNoLineChoice = errs.New("INCOMING_NO_LINE_CHOICE", "there is no new reading of the lines to choose")

// LineChoice is a reading's lines that differ from the lines a draft
// already had and that the reader may not replace (see mayFill): reading
// a document again never keeps old lines nor overwrites the user's
// without asking, the user picks one or the other (UseLineChoice,
// KeepOwnLines). The first reading of a document does not ask.
type LineChoice struct {
	Lines       []Line
	LineOrigins []LineOrigin
	// PricesIncludeTax is what the lines' prices mean.
	PricesIncludeTax bool
	// Marks and Origins are the reading's for lines, prices_include_tax
	// and line_categories, taken over with the lines.
	Marks   map[Field]Mark
	Origins map[Field]Origin
}

// Totals adds up the proposed lines as a document's would be.
func (c LineChoice) Totals() Totals {
	return Document{Lines: c.Lines, PricesIncludeTax: c.PricesIncludeTax}.Totals()
}

// lineChoiceFields are what a LineChoice decides.
var lineChoiceFields = []Field{FieldLines, FieldPrices, FieldCategories}

// offerLines keeps a reading's lines as a choice when the reading is one
// of a document read before, the reader did not fill them in, and they
// are not the lines the draft has.
func (r *Recognition) offerLines(d Document, kind Kind, p Proposal) {
	if !p.Lines.Set {
		return
	}
	r.LineChoice = nil
	if r.ReadAt == nil || kind == General || len(d.Lines) == 0 || len(p.Lines.V) == 0 || len(p.Lines.V) > MaxLines || sameLines(d.Lines, p.Lines.V) {
		return
	}
	c := &LineChoice{Lines: slices.Clone(p.Lines.V), LineOrigins: slices.Clone(p.LineOrigins), PricesIncludeTax: d.PricesIncludeTax,
		Marks: map[Field]Mark{FieldLines: p.Lines.Mark}, Origins: map[Field]Origin{}}
	if p.PricesIncludeTax.Set {
		c.PricesIncludeTax = p.PricesIncludeTax.V
		c.Marks[FieldPrices] = p.PricesIncludeTax.Mark
	}
	if p.Categories != "" {
		c.Marks[FieldCategories] = p.Categories
	}
	for _, f := range lineChoiceFields {
		if o, ok := p.Origins[f]; ok {
			c.Origins[f] = o
		}
	}
	r.LineChoice = c
}

// sameLines reports lines with the same descriptions, quantities and
// prices, in order: nothing to choose between.
func sameLines(a, b []Line) bool {
	return slices.EqualFunc(a, b, func(x, y Line) bool {
		x.Description, y.Description = strings.TrimSpace(x.Description), strings.TrimSpace(y.Description)
		return sameContent(x, y)
	})
}

// UseLineChoice replaces the draft's lines with the reading's. A line
// with the description of one the draft has keeps that line's category
// and VAT code, where it has one. The lines, and what their prices mean,
// are the reader's again; categories the user picked stay theirs.
func (r *Recognition) UseLineChoice(d *Document, now time.Time) error {
	if d.Status != Draft {
		return ErrNotDraft
	}
	c := r.LineChoice
	if c == nil {
		return ErrNoLineChoice
	}
	lines, origins := slices.Clone(c.Lines), slices.Clone(c.LineOrigins)
	r.carryCategories(d.Lines, lines, origins)
	in := d.input()
	in.Lines, in.PricesIncludeTax = lines, c.PricesIncludeTax
	if err := d.Revise(in, now); err != nil {
		return err
	}
	if r.Marks == nil {
		r.Marks = map[Field]Mark{}
	}
	if r.Origins == nil {
		r.Origins = map[Field]Origin{}
	}
	r.Touched = slices.DeleteFunc(slices.Clone(r.Touched), func(f Field) bool { return f == FieldLines || f == FieldPrices })
	for _, f := range lineChoiceFields {
		if r.IsTouched(f) {
			continue
		}
		delete(r.Marks, f)
		delete(r.Origins, f)
		if m, ok := c.Marks[f]; ok {
			r.Marks[f] = m
		}
		if o, ok := c.Origins[f]; ok {
			r.Origins[f] = o
		}
	}
	r.LineOrigins = origins
	r.LineChoice, r.UpdatedAt = nil, now
	return nil
}

// KeepOwnLines drops the reading's lines: the draft's are the user's.
func (r *Recognition) KeepOwnLines(now time.Time) error {
	if r.LineChoice == nil {
		return ErrNoLineChoice
	}
	r.Touch(FieldLines)
	r.LineChoice, r.UpdatedAt = nil, now
	return nil
}

// DropLineChoice ends a choice of lines without taking either, as the
// draft it was about is booked; it reports whether there was one.
func (r *Recognition) DropLineChoice(now time.Time) bool {
	if r.LineChoice == nil {
		return false
	}
	r.LineChoice, r.UpdatedAt = nil, now
	return true
}

// carryCategories gives each new line the category and VAT code the
// draft's line with its description (in order) has, where it has one,
// along with what is known of where it came from.
func (r Recognition) carryCategories(now, lines []Line, origins []LineOrigin) {
	for n, i := range matchLines(now, lines) {
		if i < 0 {
			continue
		}
		cur := now[n]
		cat, vat := cur.LedgerAccountID != nil, cur.VATCodeID != nil
		if cat {
			lines[i].LedgerAccountID = cur.LedgerAccountID
		}
		if vat {
			lines[i].VATCodeID, lines[i].VATRateBasisPoints, lines[i].SelfAssessed = cur.VATCodeID, cur.VATRateBasisPoints, cur.SelfAssessed
		}
		if (!cat && !vat) || i >= len(origins) {
			continue
		}
		var was LineOrigin
		if len(r.LineOrigins) == len(now) {
			was = r.LineOrigins[n]
		}
		o := origins[i]
		keepDoc := !cat && o.Category == FromEarlier || !vat && o.VAT == FromEarlier
		if cat {
			o.Category = was.Category
		}
		if vat {
			o.VAT = was.VAT
		}
		if !keepDoc {
			o.DocumentID = was.DocumentID
		}
		origins[i] = o
	}
}

// matchLines pairs each of the lines now with the first line read that
// has its description and is not taken yet: its index, or -1.
func matchLines(now, read []Line) []int {
	out, taken := make([]int, len(now)), make([]bool, len(read))
	for n, l := range now {
		key := DescriptionKey(l.Description)
		out[n] = -1
		for i := range read {
			if !taken[i] && DescriptionKey(read[i].Description) == key {
				taken[i], out[n] = true, i
				break
			}
		}
	}
	return out
}

// input is the draft's content, to revise.
func (d Document) input() Input {
	return Input{
		SupplierID: d.SupplierID, Reference: d.Reference, CorrectsReference: d.CorrectsReference, DocumentDate: d.DocumentDate, DueDate: d.DueDate,
		Currency: d.Currency, PricesIncludeTax: d.PricesIncludeTax, Notes: d.Notes, Lines: d.Lines,
	}
}
