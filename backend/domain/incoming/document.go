// Package incoming holds what a shop receives: purchase invoices and
// receipts to pay and book, credit notes its suppliers pay back, and
// general documents to keep. A document is a
// draft while its details are filled in and booked once they are complete;
// a booked document is fixed. Totals are worked out from the lines, never
// stored.
package incoming

import (
	"github.com/adirkuhn/commerceos/domain/fx"

	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrNotFound         = errs.New("INCOMING_NOT_FOUND", "incoming document not found")
	ErrNotDraft         = errs.New("INCOMING_NOT_DRAFT", "only a draft document can be changed")
	ErrNotBooked        = errs.New("INCOMING_NOT_BOOKED", "only a booked purchase invoice or receipt takes payments")
	ErrInvalidKind      = errs.New("INCOMING_INVALID_KIND", "a document is a purchase invoice, a receipt, a credit note or a general document")
	ErrSupplierMissing  = errs.New("INCOMING_SUPPLIER_MISSING", "a purchase invoice or credit note needs its supplier")
	ErrReferenceMissing = errs.New("INCOMING_REFERENCE_MISSING", "a purchase invoice or credit note needs the supplier's number for it")
	ErrReferenceTooLong = errs.New("INCOMING_REFERENCE_TOO_LONG", "a reference can be at most 100 characters")
	ErrDateMissing      = errs.New("INCOMING_DATE_MISSING", "a document needs its date")
	ErrDueBeforeDate    = errs.New("INCOMING_DUE_BEFORE_DATE", "the due date cannot be before the document date")
	ErrNoLines          = errs.New("INCOMING_NO_LINES", "a purchase invoice or receipt needs at least one line")
	ErrLinesOnGeneral   = errs.New("INCOMING_LINES_ON_GENERAL", "a general document has no lines")
	ErrTooManyLines     = errs.New("INCOMING_TOO_MANY_LINES", "a document has at most 500 lines")
	ErrLineVATMissing   = errs.New("INCOMING_LINE_VAT_MISSING", "every line needs a purchase VAT code")
	ErrLineDescription  = errs.New("INCOMING_LINE_DESCRIPTION_MISSING", "every line needs a description")
	ErrLineQuantityZero = errs.New("INCOMING_LINE_QUANTITY_ZERO", "a line's quantity cannot be zero")
	ErrUnknownVATCode   = errs.New("INCOMING_UNKNOWN_VAT_CODE", "pick one of the shop's purchase VAT codes")
	ErrInvalidCurrency  = errs.New("INCOMING_INVALID_CURRENCY", "currency is a 3-letter code")
	ErrNotesTooLong     = errs.New("INCOMING_NOTES_TOO_LONG", "notes can be at most 2000 characters")
	ErrCategoryNotCost  = errs.New("LINE_CATEGORY_NOT_COST", "a line's category is one of the shop's cost, expense or asset accounts")
	ErrPaymentZero      = errs.New("INCOMING_PAYMENT_ZERO", "a payment's amount cannot be zero")
	ErrPaymentInFuture  = errs.New("INCOMING_PAYMENT_IN_FUTURE", "a payment cannot be dated in the future")
	ErrPaymentNotFound  = errs.New("INCOMING_PAYMENT_NOT_FOUND", "payment not found")
	// ErrPaymentBooked: see invoices.ErrPaymentBooked.
	ErrPaymentBooked       = errs.New("INCOMING_PAYMENT_BOOKED", "the payment is matched with a bank transaction or booked on an account already")
	ErrHasPayments         = errs.New("INCOMING_HAS_PAYMENTS", "a document with payments cannot go back to draft; delete its payments first")
	ErrAttachmentNotFound  = errs.New("INCOMING_ATTACHMENT_NOT_FOUND", "attachment not found")
	ErrAttachmentFromOrder = errs.New("INCOMING_ATTACHMENT_FROM_ORDER", "this file belongs to the purchase order's receiving; remove it there")
	ErrFileType            = errs.New("INCOMING_FILE_TYPE", "a document's file is a PDF, PNG, JPEG or XML file")
	ErrReadingOff          = errs.New("INCOMING_READING_OFF", "documents are not read on this installation")
	ErrNothingToRead       = errs.New("INCOMING_NOTHING_TO_READ", "the document has no file to read")
	ErrNoSupplierRead      = errs.New("INCOMING_NO_SUPPLIER_READ", "nothing was read about the sender to make a supplier of")
	ErrSupplierNotSuggested = errs.New("INCOMING_SUPPLIER_NOT_SUGGESTED", "that supplier is not one suggested for the sender read; pick a suggestion or make a new supplier")
	ErrFileTooLarge        = errs.New("INCOMING_FILE_TOO_LARGE", "a file can be at most 10 MB")
	ErrNoPurchaseOrder     = errs.New("INCOMING_NO_PURCHASE_ORDER", "only a purchase order's invoice is linked to one of its deliveries")
	ErrUnknownDelivery     = errs.New("INCOMING_UNKNOWN_DELIVERY", "pick a finished delivery of this document's purchase order")
)

const (
	// MaxLines bounds a document's lines.
	MaxLines = 500
	// MaxFileBytes bounds one attached file.
	MaxFileBytes      = 10 << 20
	maxReferenceRunes = 100
	maxNotesRunes     = 2000
)

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

// Kind is what a document is.
type Kind string

const (
	PurchaseInvoice Kind = "purchase_invoice"
	Receipt         Kind = "receipt"
	// CreditNote is a supplier's correction of an invoice: money the
	// supplier owes the shop back. Its amounts are typed in as printed,
	// positive; Sign turns them around wherever they are booked or owed.
	CreditNote Kind = "credit_note"
	General    Kind = "general"
)

// Valid reports one of the kinds.
func (k Kind) Valid() bool { return k == PurchaseInvoice || k == Receipt || k == CreditNote || k == General }

// Payable reports a kind that is settled with money and booked: a
// purchase invoice, a receipt or a credit note.
func (k Kind) Payable() bool { return k == PurchaseInvoice || k == Receipt || k == CreditNote }

// Sign is how a kind's amounts, as printed, count in the books and in
// what is owed: +1 for what the shop owes its supplier, -1 for a credit
// note, which the supplier owes the shop. It is the one place the sign of
// a credit note is decided.
func (k Kind) Sign() int64 {
	if k == CreditNote {
		return -1
	}
	return 1
}

// MemoryKind is the kind whose supplier memory a kind learns from and
// fills from: a credit note's lines are a purchase invoice's.
func (k Kind) MemoryKind() Kind {
	if k == CreditNote {
		return PurchaseInvoice
	}
	return k
}

// needsSupplier reports a kind that names its supplier and the supplier's
// number for it.
func (k Kind) needsSupplier() bool { return k == PurchaseInvoice || k == CreditNote }

// Status is where a document is in its life.
type Status string

const (
	Draft  Status = "draft"
	Booked Status = "booked"
)

// Line is one line of a purchase invoice or receipt.
type Line struct {
	ID          string
	Position    int
	Description string
	// QuantityMilli is the quantity in thousandths (1500 is 1.5).
	QuantityMilli int64
	// UnitPriceMinor includes VAT when the document's prices do. It is
	// the unit price rounded half away from zero to the cent; the exact
	// price is UnitPriceE4 (fuel and energy are priced to 3 or 4 decimals).
	UnitPriceMinor int64
	// UnitPriceFractionE4 is what the exact price has below the cent, in
	// ten-thousandths of the currency, between -50 and 50: 1.879 is
	// UnitPriceMinor 188 and fraction -10. Set both with SetUnitPriceE4.
	UnitPriceFractionE4 int64
	VATCodeID      *string
	// VATRateBasisPoints is the VAT code's rate when the line was saved:
	// the code may change later, the document must not.
	VATRateBasisPoints int
	// LedgerAccountID is the line's category: a cost, expense or asset
	// account; nil books it to the shop's default costs.
	LedgerAccountID *string
	// SelfAssessed: the line's VAT code is one the shop charges itself
	// (reverse charge, EU purchases, imports). The supplier charged no
	// VAT, so none is payable on the line. Read from the code, not stored.
	SelfAssessed bool
}

// Amount is quantity x the exact unit price, rounded once to the cent,
// half away from zero.
func (l Line) Amount() int64 { return roundDiv(l.QuantityMilli*l.UnitPriceE4(), 100000) }

// Payment is money paid for a document; negative when paid back, as
// money a supplier pays on a credit note is.
type Payment struct {
	ID          string
	DocumentID  string
	PaidOn      time.Time
	AmountMinor int64
	Note        string
	// BankTransactionID is the bank transaction the payment was matched
	// from (nil for one typed in); BankLink says how: "manual" or "rule".
	BankTransactionID *string
	BankLink          string
	// BatchItemID is the supplier payment batch item the bank payment
	// pays; nil when it was not paid through a batch.
	BatchItemID *string
	// LedgerAccountID: see invoices.Payment.
	LedgerAccountID *string
	CreatedAt       time.Time
}

// FillCategories gives the lines without a category the one accounts has
// for their position, booked or not: a category is how a line is booked,
// not what the supplier billed. A line with a category keeps it. It
// returns how many lines changed.
func (d *Document) FillCategories(accounts map[int]string, now time.Time) int {
	n := 0
	for i, l := range d.Lines {
		acc, ok := accounts[l.Position]
		if !ok || acc == "" || l.LedgerAccountID != nil {
			continue
		}
		d.Lines[i].LedgerAccountID = &acc
		n++
	}
	if n > 0 {
		d.UpdatedAt = now
	}
	return n
}

// Waiting says the payment waits on the suspense account for its bank
// transaction: neither matched with one nor booked on an account.
func (p Payment) Waiting() bool { return p.BankTransactionID == nil && p.LedgerAccountID == nil }

// WaitingPayment is the first payment of amount on paidOn that waits for
// its bank transaction.
func (d Document) WaitingPayment(paidOn time.Time, amount int64) (Payment, bool) {
	on := paidOn.UTC().Truncate(24 * time.Hour)
	for _, p := range d.Payments {
		if p.Waiting() && p.AmountMinor == amount && p.PaidOn.UTC().Truncate(24*time.Hour).Equal(on) {
			return p, true
		}
	}
	return Payment{}, false
}

// Attachment is a file of a document. One from a purchase order's
// receiving (FromReceiving) is that record's own file, shown here too.
type Attachment struct {
	ID            string
	DocumentID    string
	FileName      string
	ContentType   string
	SizeBytes     int64
	SHA256        string
	URL           string
	FromReceiving bool
	CreatedAt     time.Time
}

// Document is an incoming document.
type Document struct {
	ID         string
	TenantID   string
	Kind       Kind
	Status     Status
	SupplierID *string
	// SupplierName is read with the document, for display.
	SupplierName string
	// Reference is the supplier's own number for it.
	Reference string
	// CorrectsReference is, on a credit note, the supplier's number of
	// the invoice it corrects, as printed; "" when not known or on another
	// kind.
	CorrectsReference string
	DocumentDate *time.Time
	DueDate      *time.Time
	Currency     string
	// FXRateMicros is the exchange rate of a document in another currency
	// than the shop's, as on invoices.Invoice: typed in on a draft (nil
	// takes the rate of its date), fixed when booked.
	FXRateMicros     *int64
	PricesIncludeTax bool
	Notes            string
	Lines            []Line
	// ReceivingRecordID links a purchase invoice uploaded on a purchase
	// order to that order's receiving; PurchaseOrderID is read through it.
	ReceivingRecordID *string
	PurchaseOrderID   *string
	// DeliveryID is the delivery of that order (a finished scanner
	// booking) this invoice is for; nil when not picked. The books clear
	// goods received against that delivery alone.
	DeliveryID *string
	// Email is the mail the document came in with; nil for one uploaded.
	Email       *Email
	Payments    []Payment
	Attachments []Attachment
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Input is a document's editable content.
type Input struct {
	SupplierID       *string
	Reference        string
	// CorrectsReference is kept on a credit note only.
	CorrectsReference string
	DocumentDate     *time.Time
	DueDate          *time.Time
	Currency         string
	PricesIncludeTax bool
	Notes            string
	Lines            []Line
}

// New starts a draft of a kind.
func New(tenantID string, kind Kind, currency string, now time.Time) (*Document, error) {
	if !kind.Valid() {
		return nil, ErrInvalidKind
	}
	if !currencyCode.MatchString(currency) {
		return nil, ErrInvalidCurrency
	}
	return &Document{TenantID: tenantID, Kind: kind, Status: Draft, Currency: currency, CreatedAt: now, UpdatedAt: now}, nil
}

// SetKind changes a draft's kind; a general document drops its lines.
func (d *Document) SetKind(k Kind) error {
	if d.Status != Draft {
		return ErrNotDraft
	}
	if !k.Valid() {
		return ErrInvalidKind
	}
	d.Kind = k
	if k == General {
		d.Lines = nil
	}
	if k != CreditNote {
		d.CorrectsReference = ""
	}
	return nil
}

// Revise replaces a draft's content. It checks only what a draft must
// always be; Book checks it is complete.
func (d *Document) Revise(in Input, now time.Time) error {
	if d.Status != Draft {
		return ErrNotDraft
	}
	ref := strings.TrimSpace(in.Reference)
	corrects := ""
	if d.Kind == CreditNote {
		corrects = strings.TrimSpace(in.CorrectsReference)
	}
	notes := strings.TrimSpace(in.Notes)
	switch {
	case utf8.RuneCountInString(ref) > maxReferenceRunes, utf8.RuneCountInString(corrects) > maxReferenceRunes:
		return ErrReferenceTooLong
	case utf8.RuneCountInString(notes) > maxNotesRunes:
		return ErrNotesTooLong
	case !currencyCode.MatchString(in.Currency):
		return ErrInvalidCurrency
	case len(in.Lines) > MaxLines:
		return ErrTooManyLines
	case d.Kind == General && len(in.Lines) > 0:
		return ErrLinesOnGeneral
	}
	var date, due *time.Time
	if in.DocumentDate != nil {
		v := dateOf(*in.DocumentDate)
		date = &v
	}
	if in.DueDate != nil {
		v := dateOf(*in.DueDate)
		due = &v
	}
	if date != nil && due != nil && due.Before(*date) {
		return ErrDueBeforeDate
	}
	lines := make([]Line, len(in.Lines))
	for i, l := range in.Lines {
		l.Description = strings.TrimSpace(l.Description)
		l.Position = i
		l.SetUnitPriceE4(l.UnitPriceE4())
		lines[i] = l
	}
	d.SupplierID = nonEmpty(in.SupplierID)
	d.Reference, d.CorrectsReference, d.Notes, d.Currency, d.PricesIncludeTax = ref, corrects, notes, in.Currency, in.PricesIncludeTax
	d.DocumentDate, d.DueDate, d.Lines = date, due, lines
	d.UpdatedAt = now
	return nil
}

// Complete checks a draft has what booking needs.
func (d Document) Complete() error {
	if d.Kind.needsSupplier() {
		switch {
		case d.SupplierID == nil:
			return ErrSupplierMissing
		case d.Reference == "":
			return ErrReferenceMissing
		}
	}
	if d.DocumentDate == nil {
		return ErrDateMissing
	}
	if !d.Kind.Payable() {
		return nil
	}
	if len(d.Lines) == 0 {
		return ErrNoLines
	}
	for _, l := range d.Lines {
		switch {
		case l.Description == "":
			return ErrLineDescription
		case l.QuantityMilli == 0:
			return ErrLineQuantityZero
		case l.VATCodeID == nil:
			return ErrLineVATMissing
		}
	}
	return nil
}

// SetExchangeRate types in the rate a draft in another currency is booked
// at; nil takes the rate of its date.
func (d *Document) SetExchangeRate(micros *int64, now time.Time) error {
	if d.Status != Draft {
		return ErrNotDraft
	}
	if err := fx.CheckChosenRate(micros); err != nil {
		return err
	}
	d.FXRateMicros, d.UpdatedAt = micros, now
	return nil
}

// FixExchangeRate keeps the rate the booked document is booked at (see
// fx.Freeze); lookup finds the rate of its date.
func (d *Document) FixExchangeRate(shopCurrency string, lookup func() (int64, error)) error {
	rate, err := fx.Freeze(d.Currency, shopCurrency, d.FXRateMicros, lookup)
	if err != nil {
		return err
	}
	d.FXRateMicros = rate
	return nil
}

// Book fixes a complete draft. A payable document without a due date is
// due on its date.
func (d *Document) Book(now time.Time) error {
	if d.Status != Draft {
		return ErrNotDraft
	}
	if err := d.Complete(); err != nil {
		return err
	}
	if d.Kind.Payable() && d.DueDate == nil {
		due := *d.DocumentDate
		d.DueDate = &due
	}
	d.Status, d.UpdatedAt = Booked, now
	return nil
}

// SetDelivery links a purchase order's invoice to one of the order's
// deliveries, or unlinks it with nil. Whether the delivery belongs to the
// order is the caller's check.
func (d *Document) SetDelivery(id *string, now time.Time) error {
	if d.Status != Draft {
		return ErrNotDraft
	}
	if d.ReceivingRecordID == nil {
		return ErrNoPurchaseOrder
	}
	d.DeliveryID, d.UpdatedAt = id, now
	return nil
}

// Reopen turns a booked document back into a draft, as long as no money
// is recorded against it.
func (d *Document) Reopen(now time.Time) error {
	if d.Status != Booked {
		return ErrNotDraft
	}
	if len(d.Payments) > 0 {
		return ErrHasPayments
	}
	d.Status, d.UpdatedAt = Draft, now
	return nil
}

// RateTotal is the lines of one VAT rate added up. Self-assessed lines
// are a group of their own: their VAT is reported, not paid.
type RateTotal struct {
	RateBasisPoints int
	Net             int64
	VAT             int64
	SelfAssessed    bool
}

// Totals are a document's amounts, worked out from its lines. VAT is
// what the supplier charged; SelfAssessedVAT is VAT the shop reports
// itself and is not part of Gross, the amount to pay.
type Totals struct {
	Net             int64
	VAT             int64
	SelfAssessedVAT int64
	Gross           int64
	ByRate          []RateTotal
}

// Totals adds up the lines per VAT rate.
func (d Document) Totals() Totals {
	type group struct {
		rate int
		self bool
	}
	var order []group
	sums := map[group]int64{}
	for _, l := range d.Lines {
		g := group{l.VATRateBasisPoints, l.SelfAssessed}
		if _, ok := sums[g]; !ok {
			order = append(order, g)
		}
		sums[g] += l.Amount()
	}
	var t Totals
	for _, g := range order {
		sum := sums[g]
		rt := RateTotal{RateBasisPoints: g.rate, SelfAssessed: g.self}
		if d.PricesIncludeTax && !g.self {
			rt.VAT = roundDiv(sum*int64(g.rate), int64(10000+g.rate))
			rt.Net = sum - rt.VAT
		} else {
			rt.Net = sum
			rt.VAT = roundDiv(sum*int64(g.rate), 10000)
		}
		t.ByRate = append(t.ByRate, rt)
		t.Net += rt.Net
		if g.self {
			t.SelfAssessedVAT += rt.VAT
		} else {
			t.VAT += rt.VAT
		}
	}
	t.Gross = t.Net + t.VAT
	return t
}

// Owed is what the document comes to in the books: its gross as printed,
// negative for a credit note (the supplier owes it the shop).
func (d Document) Owed() int64 { return d.Kind.Sign() * d.Totals().Gross }

// PaymentState is how far a booked document is paid.
type PaymentState string

const (
	// StateNone: a draft or a general document, nothing to pay.
	StateNone       PaymentState = ""
	StateOpen       PaymentState = "open"
	StatePartlyPaid PaymentState = "partly_paid"
	StatePaid       PaymentState = "paid"
	StateOverpaid   PaymentState = "overpaid"
	StateOverdue    PaymentState = "overdue"
)

// Settlement is what a document came to and what is left to pay.
type Settlement struct {
	Gross   int64
	Paid    int64
	Balance int64
	State   PaymentState
}

// Settlement works out what is left to pay on the day. It counts as the
// books do (see Owed): on a credit note Gross and Balance are negative and
// money received from the supplier is a negative payment.
func (d Document) Settlement(today time.Time) Settlement {
	s := Settlement{Gross: d.Owed()}
	for _, p := range d.Payments {
		s.Paid += p.AmountMinor
	}
	s.Balance = s.Gross - s.Paid
	if d.Status != Booked || !d.Kind.Payable() {
		return s
	}
	switch {
	case s.Balance == 0:
		s.State = StatePaid
	case (s.Gross >= 0 && s.Balance < 0) || (s.Gross < 0 && s.Balance > 0):
		s.State = StateOverpaid
	case s.Paid != 0:
		s.State = StatePartlyPaid
	case d.DueDate != nil && dateOf(today).After(*d.DueDate):
		s.State = StateOverdue
	default:
		s.State = StateOpen
	}
	return s
}

// NewPayment checks a payment against a booked payable document.
func (d Document) NewPayment(paidOn time.Time, amount int64, note string, today time.Time) (Payment, error) {
	if d.Status != Booked || !d.Kind.Payable() {
		return Payment{}, ErrNotBooked
	}
	if amount == 0 {
		return Payment{}, ErrPaymentZero
	}
	on := dateOf(paidOn)
	if on.After(dateOf(today)) {
		return Payment{}, ErrPaymentInFuture
	}
	return Payment{DocumentID: d.ID, PaidOn: on, AmountMinor: amount, Note: strings.TrimSpace(note)}, nil
}

// CheckFile checks an attached file's kind (as sniffed from its bytes)
// and size.
func CheckFile(contentType string, size int64) error {
	switch BaseType(contentType) {
	case "application/pdf", "image/png", "image/jpeg", "text/xml", "application/xml":
	default:
		return ErrFileType
	}
	if size <= 0 {
		return ErrFileType
	}
	if size > MaxFileBytes {
		return ErrFileTooLarge
	}
	return nil
}

// BaseType is a content type without its parameters.
func BaseType(contentType string) string {
	return strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
}

// Filter narrows a list of documents.
type Filter struct {
	Kind       Kind
	Status     Status
	SupplierID string
	From, To   *time.Time
	Query      string
	// Unlimited lists every match instead of the newest 500.
	Unlimited bool
	// Limit, above zero, lists at most that many of the newest matches.
	Limit int
}

// Repository stores documents; every call runs in the caller's tenant
// transaction.
type Repository interface {
	Create(ctx context.Context, d *Document) error
	// Update saves a document's fields and replaces its lines.
	Update(ctx context.Context, d *Document) error
	// Delete removes a document; Held refusals refuse it too.
	Delete(ctx context.Context, id string) error
	// Held refuses taking a document out of the books while something
	// hangs on it: ErrUnbookHasAssets, ErrUnbookInBatch.
	Held(ctx context.Context, id string) error
	Get(ctx context.Context, id string) (*Document, error)
	List(ctx context.Context, f Filter) ([]Document, error)
	AddPayment(ctx context.Context, p *Payment) error
	DeletePayment(ctx context.Context, documentID, paymentID string) error
	// BookPayment: see invoices.Repository.
	BookPayment(ctx context.Context, p Payment) error
	AddAttachment(ctx context.Context, a *Attachment) error
	DeleteAttachment(ctx context.Context, documentID, attachmentID string) error
	// Candidates are the shop's other documents that could duplicate d:
	// any with a file of the same hashes, or of the same supplier.
	Candidates(ctx context.Context, d Document) ([]Document, error)
	// Shared counts, for each of the files (sha256), the shop's documents
	// holding it, their own or their purchase order receiving's; in one
	// query by index. A file no document holds is left out.
	Shared(ctx context.Context, files []string) (Shared, error)
	// FindByReceivingRecord is the purchase invoice of a PO's receiving.
	FindByReceivingRecord(ctx context.Context, receivingRecordID string) (*Document, error)
}

func roundDiv(n, d int64) int64 {
	if (n < 0) != (d < 0) {
		return -((-n + d/2) / d)
	}
	return (n + d/2) / d
}

func dateOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func nonEmpty(id *string) *string {
	if id == nil || strings.TrimSpace(*id) == "" {
		return nil
	}
	v := strings.TrimSpace(*id)
	return &v
}
