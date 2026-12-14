package banking

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/sepa"
)

var (
	ErrBatchNotFound      = errs.New("BANK_BATCH_NOT_FOUND", "payment batch not found")
	ErrBatchAccount       = errs.New("BANK_BATCH_ACCOUNT", "suppliers are paid from an active euro bank account with an IBAN")
	ErrBatchDate          = errs.New("BANK_BATCH_DATE", "the payment date is today or later")
	ErrBatchEmpty         = errs.New("BANK_BATCH_EMPTY", "a payment batch pays at least one document")
	ErrBatchDuplicate     = errs.New("BANK_BATCH_DUPLICATE", "a document is in a payment batch only once")
	ErrBatchItemsInvalid  = errs.NewWithCause("BANK_BATCH_ITEMS_INVALID", "some documents cannot be paid this way")
	ErrBatchNotPayable    = errs.New("BANK_BATCH_NOT_PAYABLE", "only a booked purchase invoice or receipt with money still to pay can be paid")
	ErrBatchSupplierIBAN  = errs.New("BANK_BATCH_SUPPLIER_IBAN", "the supplier has no valid IBAN")
	ErrBatchSupplierName  = errs.New("BANK_BATCH_SUPPLIER_NAME", "the document has no supplier with a name")
	ErrBatchCurrency      = errs.New("BANK_BATCH_CURRENCY", "a payment batch pays in euros only")
	ErrBatchAmount        = errs.New("BANK_BATCH_AMOUNT", "the amount is more than zero and at most what is still to pay")
	ErrBatchInOtherBatch  = errs.New("BANK_BATCH_IN_OTHER_BATCH", "the document is already in a payment batch that is not paid yet")
	ErrBatchPaid          = errs.New("BANK_BATCH_PAID", "a payment batch with matched payments cannot be deleted; undo the matches first")
	ErrBatchNotExported   = errs.New("BANK_BATCH_NOT_EXPORTED", "download the batch's file before matching it")
	ErrBatchAmountDiffers = errs.New("BANK_BATCH_AMOUNT_DIFFERS", "the transaction's open amount is not what is still open of the batch")
	ErrBatchNoCompanyName = errs.New("BANK_BATCH_NO_COMPANY_NAME", "fill in the company's name or the bank account holder in the company settings first")

	// Paying through a Revolut payment draft.
	ErrBatchRevolutOff          = errs.New("BANK_BATCH_REVOLUT_OFF", "paying through Revolut payment drafts is switched off; an owner or admin switches it on in Settings > Bank connections")
	ErrBatchRevolutAccount      = errs.New("BANK_BATCH_REVOLUT_ACCOUNT", "pay from a euro account read through a Revolut Business connection")
	ErrBatchRevolutPermission   = errs.New("BANK_BATCH_REVOLUT_PERMISSION", "the Revolut API key lacks a permission: give it Payment drafts and Counterparties, read and write")
	ErrBatchRevolutCounterparty = errs.NewWithCause("BANK_BATCH_REVOLUT_COUNTERPARTY", "Revolut refused a supplier as a counterparty; check its name, IBAN and BIC")
	ErrBatchRevolutRefused      = errs.New("BANK_BATCH_REVOLUT_REFUSED", "Revolut refused the payment draft")
	ErrBatchRevolutUnsure       = errs.New("BANK_BATCH_REVOLUT_UNSURE", "Revolut did not answer; the batch is kept: send it again, a draft Revolut already made is found and not made twice")
	ErrBatchRevolutDraft        = errs.New("BANK_BATCH_REVOLUT_DRAFT", "this batch is paid through a Revolut payment draft; it has no file")
	ErrBatchRevolutSent         = errs.New("BANK_BATCH_REVOLUT_SENT", "the batch is already in Revolut as a payment draft")
	ErrBatchNotRevolut          = errs.New("BANK_BATCH_NOT_REVOLUT", "this batch is paid with a SEPA file, not through Revolut")
)

// BatchMethod is how a batch reaches the bank.
type BatchMethod string

const (
	// MethodSEPA is a pain.001 file the shop uploads to its bank.
	MethodSEPA BatchMethod = "sepa_file"
	// MethodRevolut is a payment draft put in Revolut Business, approved
	// and sent there by the shop; CommerceOS never sends money itself.
	MethodRevolut BatchMethod = "revolut_draft"
)

// maxDraftReference is the longest payment reference sent: what a SEPA
// transfer carries.
const maxDraftReference = 140

// BatchStatus is how far a payment batch is: made, its file downloaded,
// or every payment in it seen on the bank.
type BatchStatus string

const (
	BatchDraft    BatchStatus = "draft"
	BatchExported BatchStatus = "exported"
	BatchDone     BatchStatus = "done"
)

// PaymentBatch is a set of supplier payments from one account, sent to
// the bank as one SEPA file or put in Revolut as one payment draft.
type PaymentBatch struct {
	ID            string
	TenantID      string
	AccountID     string
	Method        BatchMethod
	ExecutionDate time.Time
	// ExportedAt is when its file was first downloaded, or when Revolut
	// made its payment draft; nil for a draft batch.
	ExportedAt *time.Time
	// RevolutDraftID is Revolut's id of the payment draft; "" until made.
	RevolutDraftID string
	CreatedBy      *string
	CreatedAt      time.Time
	Items          []BatchItem
}

// BatchItem is one payment of a batch. The supplier's name, IBAN and BIC
// are kept as they were when the batch was made: they are what the file
// sends, even if the supplier changes later.
type BatchItem struct {
	ID          string
	BatchID     string
	DocumentID  string
	AmountMinor int64
	// CreditorReference is the document's RF reference; when set, it is
	// sent instead of Remittance.
	CreditorName      string
	CreditorIBAN      string
	CreditorBIC       string
	Remittance        string
	CreditorReference string
	// PaidMinor is what bank payments matched to the item came to; read,
	// not stored.
	PaidMinor int64
}

// Open is what of the item is not seen on the bank yet.
func (it BatchItem) Open() int64 { return max(it.AmountMinor-it.PaidMinor, 0) }

// EndToEndID identifies the item's transfer; the bank sends it back on
// the statement.
func (it BatchItem) EndToEndID() string { return compactID(it.ID) }

// MessageID names the batch's file.
func (b PaymentBatch) MessageID() string { return "CO" + compactID(b.ID) }

func compactID(id string) string { return strings.ReplaceAll(id, "-", "") }

// Total is what the batch pays.
func (b PaymentBatch) Total() int64 {
	var sum int64
	for _, it := range b.Items {
		sum += it.AmountMinor
	}
	return sum
}

// OpenMinor is what of the batch is not seen on the bank yet.
func (b PaymentBatch) OpenMinor() int64 {
	var sum int64
	for _, it := range b.Items {
		sum += it.Open()
	}
	return sum
}

// OpenItems are the items not (fully) seen on the bank yet.
func (b PaymentBatch) OpenItems() []BatchItem {
	var out []BatchItem
	for _, it := range b.Items {
		if it.Open() > 0 {
			out = append(out, it)
		}
	}
	return out
}

// Status is worked out from the export and the matched payments.
func (b PaymentBatch) Status() BatchStatus {
	switch {
	case b.ExportedAt == nil:
		return BatchDraft
	case len(b.Items) > 0 && b.OpenMinor() == 0:
		return BatchDone
	default:
		return BatchExported
	}
}

// CanExport refuses a file for a batch paid through Revolut.
func (b PaymentBatch) CanExport() error {
	if b.Method == MethodRevolut {
		return ErrBatchRevolutDraft
	}
	return nil
}

// CanSendToRevolut refuses a SEPA batch and one Revolut has already.
func (b PaymentBatch) CanSendToRevolut() error {
	switch {
	case b.Method != MethodRevolut:
		return ErrBatchNotRevolut
	case b.ExportedAt != nil:
		return ErrBatchRevolutSent
	}
	return nil
}

// SentToRevolut records the payment draft Revolut made of the batch.
func (b *PaymentBatch) SentToRevolut(draftID string, at time.Time) {
	b.RevolutDraftID, b.ExportedAt = draftID, &at
}

// RevolutTitle names the batch's payment draft in Revolut; a draft with
// this title is the batch's, so sending again never makes a second.
func (b PaymentBatch) RevolutTitle() string { return "CommerceOS " + b.MessageID() }

// RevolutDraft is the batch as a payment draft from the Revolut account
// accountID: one payment per document, with its reference.
func (b PaymentBatch) RevolutDraft(accountID string) bankfeed.Draft {
	d := bankfeed.Draft{Title: b.RevolutTitle(), AccountID: accountID, Date: b.ExecutionDate}
	for _, it := range b.Items {
		ref := it.CreditorReference
		if ref == "" {
			ref = it.Remittance
		}
		if r := []rune(ref); len(r) > maxDraftReference {
			ref = string(r[:maxDraftReference])
		}
		d.Payments = append(d.Payments, bankfeed.DraftPayment{Name: it.CreditorName, IBAN: it.CreditorIBAN, BIC: it.CreditorBIC,
			AmountMinor: it.AmountMinor, Currency: "EUR", Reference: ref})
	}
	return d
}

// CanDelete refuses a batch that has payments matched to it.
func (b PaymentBatch) CanDelete() error {
	for _, it := range b.Items {
		if it.PaidMinor != 0 {
			return ErrBatchPaid
		}
	}
	return nil
}

// Payee is what a batch needs of a document it pays: what is still to pay
// and where to.
type Payee struct {
	DocumentID   string
	Reference    string
	SupplierName string
	IBAN         string
	BIC          string
	OpenMinor    int64
	Currency     string
	DueDate      *time.Time
	// Payable is a booked purchase invoice or receipt.
	Payable bool
	// InOpenBatch is set when another batch, not paid yet, holds it.
	InOpenBatch bool
	// Batch is that batch's item; nil when none holds it.
	Batch *OpenBatchItem
}

// Problem is why a payee cannot be paid in a batch, or nil.
func (p Payee) Problem(amount int64) error {
	switch {
	case !p.Payable || p.OpenMinor <= 0:
		return ErrBatchNotPayable
	case p.InOpenBatch:
		return ErrBatchInOtherBatch
	case strings.TrimSpace(p.SupplierName) == "":
		return ErrBatchSupplierName
	case !bank.ValidIBAN(bank.NormalizeIBAN(p.IBAN)):
		return ErrBatchSupplierIBAN
	case p.Currency != "EUR":
		return ErrBatchCurrency
	case amount <= 0 || amount > p.OpenMinor:
		return ErrBatchAmount
	}
	return nil
}

// BatchItemInput is a document to pay; AmountMinor 0 pays what is open.
type BatchItemInput struct {
	DocumentID  string
	AmountMinor int64
}

// BatchInput is a batch as asked for.
type BatchInput struct {
	// Method is how it reaches the bank; "" is a SEPA file.
	Method        BatchMethod
	AccountID     string
	ExecutionDate time.Time
	Items         []BatchItemInput
}

// ItemProblem is why one document of a batch cannot be paid.
type ItemProblem struct {
	DocumentID string
	Err        error
}

// CheckBatchAccount checks the account suppliers are paid from in a SEPA
// file.
func CheckBatchAccount(a Account) error {
	if a.Kind != KindBank || !a.Active || a.IBAN == "" || a.Currency != "EUR" {
		return ErrBatchAccount
	}
	return nil
}

// checkAccountFor checks the paying account for the method. A Revolut
// draft needs no IBAN of it: Revolut knows its own account; that it is
// read through Revolut is the caller's check.
func checkAccountFor(m BatchMethod, a Account) error {
	if m != MethodRevolut {
		return CheckBatchAccount(a)
	}
	if a.Kind != KindBank || !a.Active || a.Currency != "EUR" {
		return ErrBatchRevolutAccount
	}
	return nil
}

// NewBatch makes a draft batch paying the documents from account a.
// payees holds what is known of each document; a document missing from it
// cannot be paid. Problems lists each document that cannot be paid, with
// ErrBatchItemsInvalid.
func NewBatch(tenantID string, a Account, in BatchInput, payees map[string]Payee, today time.Time) (*PaymentBatch, []ItemProblem, error) {
	method := in.Method
	if method == "" {
		method = MethodSEPA
	}
	if method != MethodSEPA && method != MethodRevolut {
		return nil, nil, ErrBatchNotRevolut
	}
	if err := checkAccountFor(method, a); err != nil {
		return nil, nil, err
	}
	date := dateOnly(in.ExecutionDate)
	switch {
	case date.IsZero() || date.Before(dateOnly(today)):
		return nil, nil, ErrBatchDate
	case len(in.Items) == 0:
		return nil, nil, ErrBatchEmpty
	}
	seen := map[string]bool{}
	b := &PaymentBatch{TenantID: tenantID, AccountID: a.ID, Method: method, ExecutionDate: date}
	var problems []ItemProblem
	for _, item := range in.Items {
		if seen[item.DocumentID] {
			return nil, nil, ErrBatchDuplicate
		}
		seen[item.DocumentID] = true
		p, ok := payees[item.DocumentID]
		amount := item.AmountMinor
		if amount == 0 {
			amount = p.OpenMinor
		}
		if !ok {
			problems = append(problems, ItemProblem{DocumentID: item.DocumentID, Err: ErrBatchNotPayable})
			continue
		}
		if err := p.Problem(amount); err != nil {
			problems = append(problems, ItemProblem{DocumentID: item.DocumentID, Err: err})
			continue
		}
		it := BatchItem{DocumentID: p.DocumentID, AmountMinor: amount, CreditorName: strings.TrimSpace(p.SupplierName),
			CreditorIBAN: bank.NormalizeIBAN(p.IBAN), CreditorBIC: bank.NormalizeBIC(p.BIC)}
		ref := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(p.Reference), " ", ""))
		if invoices.ValidRF(ref) {
			it.CreditorReference = ref
		} else {
			it.Remittance = strings.TrimSpace(p.Reference)
		}
		b.Items = append(b.Items, it)
	}
	if len(problems) > 0 {
		return nil, problems, ErrBatchItemsInvalid
	}
	return b, nil, nil
}

// SEPA is the batch as a pain.001 transfer from account a, in the name of
// debtorName.
func (b PaymentBatch) SEPA(debtorName string, a Account, now time.Time) sepa.Transfer {
	out := sepa.Batch{ID: b.MessageID(), ExecutionDate: b.ExecutionDate, DebtorName: debtorName, DebtorIBAN: a.IBAN}
	for _, it := range b.Items {
		out.Transactions = append(out.Transactions, sepa.Transaction{
			EndToEndID: it.EndToEndID(), AmountMinor: it.AmountMinor, Currency: "EUR",
			CreditorName: it.CreditorName, CreditorIBAN: it.CreditorIBAN, CreditorBIC: it.CreditorBIC,
			Remittance: it.Remittance, CreditorReference: it.CreditorReference,
		})
	}
	return sepa.Transfer{MessageID: b.MessageID(), Created: now, InitiatorName: debtorName, Batches: []sepa.Batch{out}}
}

// SuggestBatches are the downloaded batches a single debit could pay in
// one go: money out whose open amount is what is still open of the batch.
func SuggestBatches(t Transaction, batches []PaymentBatch) []PaymentBatch {
	open := t.OpenMinor()
	if open >= 0 {
		return nil
	}
	var out []PaymentBatch
	for _, b := range batches {
		if b.Status() == BatchExported && b.OpenMinor() == -open && len(b.OpenItems()) > 1 {
			out = append(out, b)
		}
	}
	return out
}

func dateOnly(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// OpenBatchItem is an item of a downloaded batch a document is in that is
// not seen on the bank yet.
type OpenBatchItem struct {
	ItemID        string
	BatchID       string
	DocumentID    string
	Open          int64
	ExecutionDate time.Time
	Exported      bool
	CreditorIBAN  string
	Method        BatchMethod
}

// BatchRepository keeps payment batches. Every call runs in the caller's
// tenant transaction.
type BatchRepository interface {
	CreateBatch(ctx context.Context, b *PaymentBatch) error
	// GetBatch reads a batch with its items and what is paid of each.
	GetBatch(ctx context.Context, id string) (*PaymentBatch, error)
	ListBatches(ctx context.Context) ([]PaymentBatch, error)
	MarkExported(ctx context.Context, id string, at time.Time) error
	// MarkSentToRevolut records the payment draft Revolut made of a batch.
	MarkSentToRevolut(ctx context.Context, id, draftID string, at time.Time) error
	DeleteBatch(ctx context.Context, id string) error
	// OpenItems are the not yet paid items of batches holding any of the
	// documents (all documents when ids is nil).
	OpenItems(ctx context.Context, documentIDs []string) ([]OpenBatchItem, error)
	// SupplierBankDetails are the name, IBAN and BIC of the suppliers.
	SupplierBankDetails(ctx context.Context, ids []string) (map[string]SupplierBank, error)
}

// SupplierBank is what a transfer needs of a supplier.
type SupplierBank struct {
	Name string
	IBAN string
	BIC  string
}
