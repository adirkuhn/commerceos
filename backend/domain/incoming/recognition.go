package incoming

import (
	"context"
	"slices"
	"time"
)

// Field is a part of a document the reader may fill in.
type Field string

const (
	FieldKind         Field = "kind"
	FieldSupplier     Field = "supplier"
	FieldReference    Field = "reference"
	FieldDocumentDate Field = "document_date"
	FieldDueDate      Field = "due_date"
	FieldCurrency     Field = "currency"
	FieldPrices       Field = "prices_include_tax"
	FieldLines        Field = "lines"
	// FieldCategories is the lines' categories and VAT codes when they
	// came from the supplier's earlier documents rather than the file.
	FieldCategories Field = "line_categories"
)

// Mark says where a filled-in value came from.
type Mark string

const (
	// MarkRead was read from the file and the reader is sure of it.
	MarkRead Mark = "read"
	// MarkUnsure was read from the file but should be checked.
	MarkUnsure Mark = "unsure"
	// MarkMemory comes from the supplier: its earlier documents or its
	// payment term.
	MarkMemory Mark = "memory"
)

// ReadStatus is where reading a document's file is.
type ReadStatus string

const (
	ReadPending ReadStatus = "pending"
	ReadDone    ReadStatus = "done"
	// ReadFailed: the file could not be read now (storage, OCR service).
	ReadFailed ReadStatus = "failed"
	// ReadUnreadable: nothing in the file can be read without OCR, or it
	// is no kind of file the reader knows.
	ReadUnreadable ReadStatus = "unreadable"
)

// ReadSupplier is what the file says about its sender, kept to make a
// supplier of when none matched.
type ReadSupplier struct {
	Name      string `json:"name,omitempty"`
	VATNumber string `json:"vat_number,omitempty"`
	KVK       string `json:"kvk,omitempty"`
	IBAN      string `json:"iban,omitempty"`
	Email     string `json:"email,omitempty"`
	Website   string `json:"website,omitempty"`
	Address1  string `json:"address1,omitempty"`
	Zipcode   string `json:"zipcode,omitempty"`
	City      string `json:"city,omitempty"`
	Country   string `json:"country,omitempty"`
	Phone     string `json:"phone,omitempty"`
}

// Empty reports that nothing was read about the sender.
func (s ReadSupplier) Empty() bool { return s == ReadSupplier{} }

// Recognition is what reading a draft's file did to it: which fields it
// filled in and how sure it is of each, and which fields the user changed
// since (Touched), which a later reading leaves alone.
type Recognition struct {
	DocumentID string
	TenantID   string
	Status     ReadStatus
	// Source is how the file was read: e_invoice, text, ocr or ai.
	Source    string
	ErrorCode string
	Marks     map[Field]Mark
	// Origins says more about the marked fields, and LineOrigins about the
	// lines by position; neither is there for a reading from before they
	// were kept.
	Origins     map[Field]Origin
	LineOrigins []LineOrigin
	Touched     []Field
	Supplier    ReadSupplier
	// ReadTotalMinor is the total incl. VAT printed on the file, to
	// compare with the lines.
	ReadTotalMinor *int64
	// MemoryDocumentID is the earlier document the supplier's categories
	// were taken from.
	MemoryDocumentID *string
	// LineChoice is a reading's other lines, for the user to choose; nil
	// when there is nothing to choose.
	LineChoice *LineChoice
	ReadAt     *time.Time
	UpdatedAt  time.Time
	// AIReads is how many times the shop's AI connection was asked to
	// read this document; reading it again stops asking at MaxAIReads.
	AIReads int
	// AIReadReservations are the AI reads of AIReads taken by readers
	// still at work (ReserveAIRead), each its own: a reader ends only its
	// own.
	AIReadReservations []AIReadReservation
}

// AIReadReservation is one AI read a reader took before asking the AI
// connection, and when.
type AIReadReservation struct {
	ID string    `json:"id"`
	At time.Time `json:"at"`
}

// MaxAIReads caps how often one document is sent to the shop's AI
// connection, however often it is read again: each ask costs the shop.
const MaxAIReads = 3

// MayAskAI says whether the AI connection may still be asked to read the
// document of r; a nil r (never read) may.
func (r *Recognition) MayAskAI() bool {
	return r == nil || r.AIReads < MaxAIReads
}

// AIReadReservationTimeout is how long a reserved AI read may wait for
// its reader: a reader that crashed between reserving and recording its
// read never gives it back, so older reservations are given back by the
// next reader that reserves one. Far longer than reading a file takes,
// and longer than AIReadTimeout.
const AIReadReservationTimeout = 15 * time.Minute

// AIReadTimeout is how long a reader may ask the AI connection to read a
// file, counted from its reservation (ReserveAIRead), so reading the file
// first takes from it: shorter than AIReadReservationTimeout, so a
// reader's reservation is not taken as stale while it may still ask the
// AI or wait for it.
const AIReadTimeout = 10 * time.Minute

// ReserveAIRead takes one of the document's AI reads, as reservation id,
// before the AI connection is asked: false when none is left. Taken under
// the recognition's lock (RecognitionLocker), two readers at once cannot
// both take the last one. Reservations older than AIReadReservationTimeout
// are given back first. The reader ends its reservation with KeepAIRead
// or ReleaseAIRead.
func (r *Recognition) ReserveAIRead(id string, now time.Time) bool {
	r.AIReadReservations = slices.DeleteFunc(r.AIReadReservations, func(res AIReadReservation) bool {
		stale := !now.Before(res.At.Add(AIReadReservationTimeout))
		if stale {
			r.AIReads = max(r.AIReads-1, 0)
		}
		return stale
	})
	if !r.MayAskAI() {
		return false
	}
	r.AIReads++
	r.AIReadReservations = append(r.AIReadReservations, AIReadReservation{ID: id, At: now})
	return true
}

// KeepAIRead ends reservation id, whose AI connection was asked: the read
// counts. Should it have been given back as stale meanwhile, the read is
// counted again, as the AI was asked all the same.
func (r *Recognition) KeepAIRead(id string) {
	if !r.endReservation(id) {
		r.AIReads++
	}
}

// ReleaseAIRead gives reservation id back when the AI connection was not
// asked after all. A reservation given back already (stale) is not given
// back twice.
func (r *Recognition) ReleaseAIRead(id string) {
	if r.endReservation(id) {
		r.AIReads = max(r.AIReads-1, 0)
	}
}

// endReservation removes reservation id: false when there is none.
func (r *Recognition) endReservation(id string) bool {
	i := slices.IndexFunc(r.AIReadReservations, func(res AIReadReservation) bool { return res.ID == id })
	if i < 0 {
		return false
	}
	r.AIReadReservations = slices.Delete(r.AIReadReservations, i, i+1)
	return true
}

// NewRecognition starts a pending reading of a document.
func NewRecognition(d Document, now time.Time) *Recognition {
	return &Recognition{DocumentID: d.ID, TenantID: d.TenantID, Status: ReadPending, Marks: map[Field]Mark{}, UpdatedAt: now}
}

// Restart asks for the file to be read again; the user's changes stay
// theirs. A choice of lines waits for the new reading.
func (r *Recognition) Restart(now time.Time) {
	r.Status, r.ErrorCode, r.UpdatedAt = ReadPending, "", now
	r.LineChoice = nil
}

// Fail records that the file could not be read.
func (r *Recognition) Fail(status ReadStatus, code string, now time.Time) {
	r.Status, r.ErrorCode, r.UpdatedAt = status, code, now
}

// IsTouched reports a field the user changed.
func (r Recognition) IsTouched(f Field) bool { return slices.Contains(r.Touched, f) }

// Touch records that the user changed a field: it is no longer the
// reader's.
func (r *Recognition) Touch(f Field) {
	delete(r.Marks, f)
	delete(r.Origins, f)
	if !r.IsTouched(f) {
		r.Touched = append(r.Touched, f)
	}
}

// Proposed is a value the reader proposes for a field.
type Proposed[T any] struct {
	V    T
	Set  bool
	Mark Mark
}

// Propose proposes v, marked.
func Propose[T any](v T, m Mark) Proposed[T] { return Proposed[T]{V: v, Set: true, Mark: m} }

// Proposal is what a reading proposes for a draft.
type Proposal struct {
	Kind             Proposed[Kind]
	SupplierID       Proposed[string]
	Reference        Proposed[string]
	DocumentDate     Proposed[time.Time]
	DueDate          Proposed[time.Time]
	Currency         Proposed[string]
	PricesIncludeTax Proposed[bool]
	Lines            Proposed[[]Line]
	// Categories is set when categories or VAT codes on Lines came from
	// the supplier's earlier documents.
	Categories Mark
	// Origins and LineOrigins (one per line) are kept for what is filled in.
	Origins     map[Field]Origin
	LineOrigins []LineOrigin
}

// mayFill reports whether the reader may set a field: never one the user
// changed; else one it filled before or one still empty. Lines are the
// exception: none is nothing of the user's to keep.
func (r Recognition) mayFill(d Document, f Field) bool {
	if (f == FieldLines || f == FieldCategories) && len(d.Lines) == 0 {
		return true
	}
	if r.IsTouched(f) {
		return false
	}
	if _, ok := r.Marks[f]; ok {
		return true
	}
	switch f {
	case FieldKind:
		return d.Kind.Payable()
	case FieldSupplier:
		return d.SupplierID == nil
	case FieldReference:
		return d.Reference == ""
	case FieldDocumentDate:
		return d.DocumentDate == nil
	case FieldDueDate:
		return d.DueDate == nil
	case FieldLines, FieldCategories:
		return false
	}
	// currency and prices incl. VAT start as the shop's defaults.
	return true
}

// Apply fills a draft with what the reader proposes, where it may (see
// mayFill), and returns the fields it set. A general document takes no
// lines; a due date before the date is left out. Whether prices include VAT
// changes only along with the lines, whose amounts it is about. Lines read
// again that it may not fill in are kept as a choice (LineChoice).
func (r *Recognition) Apply(d *Document, p Proposal, now time.Time) ([]Field, error) {
	if d.Status != Draft {
		return nil, ErrNotDraft
	}
	if r.Marks == nil {
		r.Marks = map[Field]Mark{}
	}
	if r.Origins == nil {
		r.Origins = map[Field]Origin{}
	}
	in := d.input()
	kind := d.Kind
	var filled []Field
	may := func(f Field, set bool) bool { return set && r.mayFill(*d, f) }
	mark := func(f Field, m Mark) {
		r.Marks[f] = m
		delete(r.Origins, f)
		if o, ok := p.Origins[f]; ok {
			r.Origins[f] = o
		}
		filled = append(filled, f)
	}
	if may(FieldKind, p.Kind.Set) && p.Kind.V.Payable() {
		kind = p.Kind.V
		mark(FieldKind, p.Kind.Mark)
	}
	if may(FieldSupplier, p.SupplierID.Set) && p.SupplierID.V != "" {
		id := p.SupplierID.V
		in.SupplierID = &id
		mark(FieldSupplier, p.SupplierID.Mark)
	}
	if may(FieldReference, p.Reference.Set) && p.Reference.V != "" {
		in.Reference = truncate(p.Reference.V, maxReferenceRunes)
		mark(FieldReference, p.Reference.Mark)
	}
	if may(FieldDocumentDate, p.DocumentDate.Set) {
		v := dateOf(p.DocumentDate.V)
		in.DocumentDate = &v
		mark(FieldDocumentDate, p.DocumentDate.Mark)
	}
	if may(FieldDueDate, p.DueDate.Set) && (in.DocumentDate == nil || !dateOf(p.DueDate.V).Before(*in.DocumentDate)) {
		v := dateOf(p.DueDate.V)
		in.DueDate = &v
		mark(FieldDueDate, p.DueDate.Mark)
	}
	if may(FieldCurrency, p.Currency.Set) && currencyCode.MatchString(p.Currency.V) {
		in.Currency = p.Currency.V
		mark(FieldCurrency, p.Currency.Mark)
	}
	fillLines := kind != General && may(FieldLines, p.Lines.Set) && len(p.Lines.V) > 0 && len(p.Lines.V) <= MaxLines
	if fillLines && len(d.Lines) > 0 && r.IsTouched(FieldCategories) {
		fillLines = r.keepCategories(d.Lines, &p)
	}
	if fillLines {
		r.LineChoice = nil
	} else {
		r.offerLines(*d, kind, p)
	}
	if (fillLines || len(d.Lines) == 0) && may(FieldPrices, p.PricesIncludeTax.Set) {
		in.PricesIncludeTax = p.PricesIncludeTax.V
		mark(FieldPrices, p.PricesIncludeTax.Mark)
	}
	if fillLines {
		if len(d.Lines) == 0 {
			r.Touched = slices.DeleteFunc(slices.Clone(r.Touched), func(f Field) bool { return f == FieldLines || f == FieldCategories })
		}
		in.Lines = p.Lines.V
		r.LineOrigins = slices.Clone(p.LineOrigins)
		m := p.Lines.Mark
		if p.PricesIncludeTax.Set && p.PricesIncludeTax.V != in.PricesIncludeTax {
			// The user set it the other way: the amounts may mean another.
			m = MarkUnsure
		}
		mark(FieldLines, m)
		if p.Categories != "" && may(FieldCategories, true) {
			mark(FieldCategories, p.Categories)
		}
	}
	if in.DueDate != nil && in.DocumentDate != nil && in.DueDate.Before(*in.DocumentDate) {
		in.DueDate = d.DueDate
		if in.DueDate != nil && in.DueDate.Before(*in.DocumentDate) {
			in.DueDate = nil
		}
	}
	if kind != d.Kind {
		if err := d.SetKind(kind); err != nil {
			return nil, err
		}
	}
	if err := d.Revise(in, now); err != nil {
		return nil, err
	}
	r.UpdatedAt = now
	return filled, nil
}

// keepCategories gives the lines read again (p) the category and VAT code
// that the same lines (by description, in order) have now, the user's
// choice, and what is known of where those came from. It reports false when
// a line is not there anymore: its choice would be lost.
func (r Recognition) keepCategories(now []Line, p *Proposal) bool {
	match := matchLines(now, p.Lines.V)
	if slices.Contains(match, -1) {
		return false
	}
	out, origins := slices.Clone(p.Lines.V), slices.Clone(p.LineOrigins)
	for n, i := range match {
		l := now[n]
		out[i].LedgerAccountID, out[i].VATCodeID = l.LedgerAccountID, l.VATCodeID
		out[i].VATRateBasisPoints, out[i].SelfAssessed = l.VATRateBasisPoints, l.SelfAssessed
		if i < len(origins) {
			o := LineOrigin{Source: origins[i].Source}
			if len(r.LineOrigins) == len(now) {
				was := r.LineOrigins[n]
				o.Category, o.VAT, o.DocumentID = was.Category, was.VAT, was.DocumentID
			}
			origins[i] = o
		}
	}
	p.Lines.V, p.LineOrigins = out, origins
	return true
}

// NoteEdits records the fields a user's save changed (before -> after) as
// touched: from then on they are the user's.
func (r *Recognition) NoteEdits(before, after Document) {
	eqDate := func(a, b *time.Time) bool { return (a == nil && b == nil) || (a != nil && b != nil && a.Equal(*b)) }
	changed := map[Field]bool{
		FieldKind:         before.Kind != after.Kind,
		FieldSupplier:     !eqPtr(before.SupplierID, after.SupplierID),
		FieldReference:    before.Reference != after.Reference,
		FieldDocumentDate: !eqDate(before.DocumentDate, after.DocumentDate),
		FieldDueDate:      !eqDate(before.DueDate, after.DueDate),
		FieldCurrency:     before.Currency != after.Currency,
		FieldPrices:       before.PricesIncludeTax != after.PricesIncludeTax,
	}
	sameLines, sameCategories := len(before.Lines) == len(after.Lines), len(before.Lines) == len(after.Lines)
	for i := 0; sameLines && i < len(before.Lines); i++ {
		a, b := before.Lines[i], after.Lines[i]
		if !sameContent(a, b) {
			sameLines = false
		}
		if !eqPtr(a.LedgerAccountID, b.LedgerAccountID) || !eqPtr(a.VATCodeID, b.VATCodeID) {
			sameCategories = false
		}
	}
	changed[FieldLines] = !sameLines
	changed[FieldCategories] = !sameCategories
	if !sameLines {
		r.LineChoice = nil
	}
	r.LineOrigins = edited(r.LineOrigins, before.Lines, after.Lines)
	for _, f := range []Field{FieldKind, FieldSupplier, FieldReference, FieldDocumentDate, FieldDueDate, FieldCurrency, FieldPrices, FieldLines, FieldCategories} {
		if changed[f] {
			r.Touch(f)
		}
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// RecognitionRepository stores Recognitions; RLS scopes it to the tenant
// in ctx.
type RecognitionRepository interface {
	// GetRecognition returns nil, nil for a document never read.
	GetRecognition(ctx context.Context, documentID string) (*Recognition, error)
	SaveRecognition(ctx context.Context, r *Recognition) error
}

// RecognitionLocker is a RecognitionRepository that also locks a
// document's recognition for its reader.
type RecognitionLocker interface {
	RecognitionRepository
	// LockRecognition returns the document's recognition locked until the
	// transaction in ctx ends (SELECT … FOR UPDATE), first storing a
	// pending one when it has none: readers of one document take turns.
	LockRecognition(ctx context.Context, d Document, now time.Time) (*Recognition, error)
}
