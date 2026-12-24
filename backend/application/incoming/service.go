// Package incoming holds the use cases of incoming documents: uploaded or
// started empty as drafts, filled in, booked, paid by hand, and deleted
// while still drafts.
package incoming

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	apppaydedupe "github.com/adirkuhn/commerceos/application/paydedupe"
	"github.com/adirkuhn/commerceos/application/shopday"
	"github.com/adirkuhn/commerceos/domain/customfields"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
	"github.com/adirkuhn/commerceos/domain/pms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Upload is a file sent with a document.
type Upload struct {
	Name string
	Data []byte
}

// File is an attachment read back.
type File struct {
	Name        string
	ContentType string
	Data        []byte
}

// LineInput is a line as entered.
type LineInput struct {
	Description    string
	QuantityMilli  int64
	UnitPriceMinor int64
	// UnitPriceE4 is the exact unit price in ten-thousandths (1.879 is
	// 18790); when set it wins over UnitPriceMinor.
	UnitPriceE4     *int64
	VATCodeID       *string
	LedgerAccountID *string
}

// UpdateInput is a draft's content; Kind "" keeps its kind.
type UpdateInput struct {
	Kind       incoming.Kind
	SupplierID *string
	Reference  string
	// CorrectsReference is kept on a credit note only.
	CorrectsReference string
	DocumentDate      *time.Time
	DueDate           *time.Time
	Currency          string
	PricesIncludeTax  bool
	Notes             string
	Lines             []LineInput
}

// PaymentInput is a payment as entered.
type PaymentInput struct {
	PaidOn      time.Time
	AmountMinor int64
	Note        string
	// LedgerAccountID is the account a payment that did not pass the bank
	// was booked on (paid from a lease or a loan, a difference written
	// off); nil waits on the suspense account for its bank transaction.
	LedgerAccountID *string
	// Source is the source recording it (an import) and the id it gave
	// the payment; nil for one typed in. A payment from a source is
	// recorded once: when the document has it already (from any source,
	// see application/paydedupe Recorded) it is linked to that one.
	Source *dedupe.Ref
}

// WithPaymentRefs keeps the ids sources gave payments, so a source's
// payment the document has already is linked, not recorded twice.
func (s *Service) WithPaymentRefs(r paydedupe.Refs) *Service {
	s.payRefs = r
	return s
}

// recordedPayment is the document's payment the source's one is, if
// stored already; a new link is recorded as an event.
func (s *Service) recordedPayment(ctx context.Context, d *incoming.Document, in PaymentInput) (bool, error) {
	if in.Source == nil || s.payRefs == nil {
		return false, nil
	}
	stored := make([]paydedupe.Payment, len(d.Payments))
	for i, p := range d.Payments {
		stored[i] = PaymentOf(p)
	}
	id, found, linked, err := apppaydedupe.Recorded(ctx, s.payRefs, paydedupe.OnIncoming, stored, *in.Source,
		paydedupe.Candidate{PaidOn: in.PaidOn, AmountMinor: in.AmountMinor})
	if err != nil || !linked {
		return found, err
	}
	return true, eventrecord.Record(ctx, s.outbox, events.IncomingPaymentSourceLinked, id, eventrecord.Data{
		"document_id": d.ID, "source": in.Source.Source,
	})
}

// PaymentOf is a document's payment as payment dedupe compares it.
func PaymentOf(p incoming.Payment) paydedupe.Payment {
	return paydedupe.Payment{ID: p.ID, DocumentID: p.DocumentID, PaidOn: p.PaidOn, AmountMinor: p.AmountMinor,
		BankTransactionID: p.BankTransactionID, LedgerAccountID: p.LedgerAccountID, CreatedAt: p.CreatedAt}
}

// Listed is a document of a list, with whether it may be a duplicate.
type Listed struct {
	incoming.Document
	PossibleDuplicate bool
}

// Service runs the incoming document use cases, each in its own tenant
// transaction.
type Service struct {
	db     *gorm.DB
	repo   incoming.Repository
	vat    vat.Repository
	shop   settingsDomain.Repository
	files  pms.FileStorage
	outbox eventrecord.Enqueuer
	now    func() time.Time
	// reading is nil when files are not read (see WithReading).
	reading *reading
	// emails is nil when documents do not come in by mail (see WithEmails).
	emails incoming.EmailRepository
	// ignored is the mailbox's ignore list (see WithIgnoredSenders).
	ignored SenderIgnorer
	// deliveries is nil when purchase order deliveries are not listed (see
	// WithDeliveries).
	deliveries incoming.Deliveries
	// fields is nil when custom fields are not checked (see
	// WithCustomFields).
	fields requiredFields
	// rates is nil when documents in another currency are booked only
	// with a rate typed in (see WithRates).
	rates rateFinder
	// thumbs is nil when documents have no thumbnails (see WithThumbnails).
	thumbs *thumbnails
	// dedupe is nil when documents stored twice are neither looked for
	// nor merged (see WithDedupe).
	dedupe *Dedupe
	// payRefs is nil when a source's payment is recorded without looking
	// for it (see WithPaymentRefs).
	payRefs paydedupe.Refs
}

// requiredFields checks, in the caller's transaction, that a record has
// the shop's required custom fields filled in (application/customfields).
type requiredFields interface {
	Check(ctx context.Context, entity customfields.Entity, entityID, lang string) error
}

// WithCustomFields refuses to book a document while a required custom
// field is empty.
func (s *Service) WithCustomFields(r requiredFields) *Service {
	s.fields = r
	return s
}

// WithDeliveries lets a purchase order's invoice be linked to one of the
// order's deliveries.
func (s *Service) WithDeliveries(d incoming.Deliveries) *Service {
	s.deliveries = d
	return s
}

// DeliveryInput names the delivery a purchase order's invoice is for; nil
// unlinks it.
type DeliveryInput struct {
	DeliveryID *string
}

// Deliveries lists the finished deliveries of the purchase order a
// document is the invoice of; none for any other document.
func (s *Service) Deliveries(ctx context.Context, id string) ([]incoming.Delivery, error) {
	var out []incoming.Delivery
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if d.PurchaseOrderID == nil || s.deliveries == nil {
			return nil
		}
		out, err = s.deliveries.ForOrder(ctx, *d.PurchaseOrderID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("incomingDeliveries: %w", err)
	}
	return out, nil
}

// SetDelivery links a draft purchase order invoice to one of its order's
// finished deliveries, or unlinks it.
func (s *Service) SetDelivery(ctx context.Context, id string, in DeliveryInput) (*incoming.Document, error) {
	return s.change(ctx, id, "setIncomingDelivery", func(ctx context.Context, d *incoming.Document) (events.ActionType, eventrecord.Data, error) {
		if err := d.SetDelivery(in.DeliveryID, s.now().UTC()); err != nil {
			return events.ActionType{}, nil, err
		}
		linked := ""
		if in.DeliveryID != nil {
			if err := s.checkDelivery(ctx, d, *in.DeliveryID); err != nil {
				return events.ActionType{}, nil, err
			}
			linked = *in.DeliveryID
		}
		repost, err := s.repost(ctx, d)
		if err != nil {
			return events.ActionType{}, nil, err
		}
		return events.IncomingDocumentDeliverySet, eventrecord.Data{"delivery_id": linked, "repost_document_ids": repost}, nil
	})
}

// repost are the order's other booked invoices without a delivery: what
// they clear changes once this one names (or stops naming) a delivery.
func (s *Service) repost(ctx context.Context, d *incoming.Document) ([]string, error) {
	out := []string{}
	if d.PurchaseOrderID == nil || s.deliveries == nil {
		return out, nil
	}
	ids, err := s.deliveries.BookedWithoutDelivery(ctx, *d.PurchaseOrderID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if id != d.ID {
			out = append(out, id)
		}
	}
	return out, nil
}

func (s *Service) checkDelivery(ctx context.Context, d *incoming.Document, deliveryID string) error {
	if d.PurchaseOrderID == nil || s.deliveries == nil {
		return incoming.ErrUnknownDelivery
	}
	all, err := s.deliveries.ForOrder(ctx, *d.PurchaseOrderID)
	if err != nil {
		return err
	}
	for _, x := range all {
		if x.ID == deliveryID {
			return nil
		}
	}
	return incoming.ErrUnknownDelivery
}

func NewService(db *gorm.DB, repo incoming.Repository, vatCodes vat.Repository, shop settingsDomain.Repository, files pms.FileStorage, outbox eventrecord.Enqueuer) *Service {
	return &Service{db: db, repo: repo, vat: vatCodes, shop: shop, files: files, outbox: outbox, now: time.Now}
}

// WithClock sets what "today" is, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// stored is a file saved to storage before its row is written.
type stored struct {
	att  incoming.Attachment
	data []byte
}

// store checks and saves files; on any refusal nothing is kept.
func (s *Service) store(ctx context.Context, uploads []Upload) ([]stored, error) {
	tenantID := tenant.IDFromContext(ctx)
	out := make([]stored, 0, len(uploads))
	for _, u := range uploads {
		ct := Sniff(u.Data)
		if err := incoming.CheckFile(ct, int64(len(u.Data))); err != nil {
			s.drop(ctx, out)
			return nil, err
		}
		sum := sha256.Sum256(u.Data)
		name := cleanName(u.Name)
		url, err := s.files.Save(ctx, tenantID, name, bytes.NewReader(u.Data))
		if err != nil {
			s.drop(ctx, out)
			return nil, fmt.Errorf("store file: %w", err)
		}
		out = append(out, stored{att: incoming.Attachment{
			FileName: name, ContentType: ct, SizeBytes: int64(len(u.Data)), SHA256: hex.EncodeToString(sum[:]), URL: url,
		}, data: u.Data})
	}
	return out, nil
}

func (s *Service) drop(ctx context.Context, files []stored) {
	for _, f := range files {
		s.deleteFile(ctx, f.att.URL)
	}
}

func (s *Service) deleteFile(ctx context.Context, url string) {
	if err := s.files.Delete(ctx, url); err != nil {
		log.Printf("incoming: delete stored file: %v", err)
	}
}

// Create starts a draft of a kind, with any files sent along. The
// currency is the shop's unless given.
func (s *Service) Create(ctx context.Context, kind incoming.Kind, currency string, uploads []Upload) (*incoming.Document, error) {
	if !kind.Valid() {
		return nil, incoming.ErrInvalidKind
	}
	files, err := s.store(ctx, uploads)
	if err != nil {
		return nil, fmt.Errorf("createIncoming: %w", err)
	}
	var out *incoming.Document
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		cur := strings.ToUpper(strings.TrimSpace(currency))
		if cur == "" {
			shop, err := s.shop.Get(ctx)
			if err != nil {
				return err
			}
			cur = firstOf(shop.DefaultCurrency, "EUR")
		}
		now := s.now().UTC()
		d, err := incoming.New(tenant.IDFromContext(ctx), kind, cur, now)
		if err != nil {
			return err
		}
		if err := s.repo.Create(ctx, d); err != nil {
			return err
		}
		for _, f := range files {
			a := f.att
			a.DocumentID, a.CreatedAt = d.ID, now
			if err := s.repo.AddAttachment(ctx, &a); err != nil {
				return err
			}
		}
		if out, err = s.repo.Get(ctx, d.ID); err != nil {
			return err
		}
		if len(files) > 0 {
			if err := s.requestRead(ctx, *out, false, false); err != nil {
				return err
			}
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingDocumentCreated, d.ID, eventrecord.Data{"kind": string(kind), "files": len(files)})
	})
	if err != nil {
		s.drop(ctx, files)
		return nil, fmt.Errorf("createIncoming: %w", err)
	}
	return out, nil
}

// Update replaces a draft's content.
func (s *Service) Update(ctx context.Context, id string, in UpdateInput) (*incoming.Document, error) {
	var out *incoming.Document
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if in.Kind != "" && in.Kind != d.Kind {
			if err := d.SetKind(in.Kind); err != nil {
				return err
			}
		}
		lines, err := s.lines(ctx, in.Lines)
		if err != nil {
			return err
		}
		before := *d
		before.Lines = append([]incoming.Line(nil), d.Lines...)
		if err := d.Revise(incoming.Input{
			SupplierID: in.SupplierID, Reference: in.Reference, CorrectsReference: in.CorrectsReference, DocumentDate: in.DocumentDate, DueDate: in.DueDate,
			Currency: strings.ToUpper(strings.TrimSpace(in.Currency)), PricesIncludeTax: in.PricesIncludeTax, Notes: in.Notes, Lines: lines,
		}, s.now().UTC()); err != nil {
			return err
		}
		if err := s.repo.Update(ctx, d); err != nil {
			return err
		}
		if err := s.noteEdits(ctx, before, *d); err != nil {
			return err
		}
		if out, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingDocumentUpdated, id, eventrecord.Data{"kind": string(d.Kind), "lines": len(d.Lines)})
	})
	if err != nil {
		return nil, fmt.Errorf("updateIncoming: %w", err)
	}
	return out, nil
}

func (s *Service) lines(ctx context.Context, in []LineInput) ([]incoming.Line, error) {
	if len(in) == 0 {
		return nil, nil
	}
	all, err := s.vat.List(ctx)
	if err != nil {
		return nil, err
	}
	codes := map[string]vat.Code{}
	for _, c := range all {
		if c.Kind == vat.Purchase && c.Active {
			codes[c.ID] = c
		}
	}
	out := make([]incoming.Line, len(in))
	for i, l := range in {
		line := incoming.Line{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, LedgerAccountID: nonEmpty(l.LedgerAccountID)}
		if l.UnitPriceE4 != nil {
			line.SetUnitPriceE4(*l.UnitPriceE4)
		}
		if id := nonEmpty(l.VATCodeID); id != nil {
			code, ok := codes[*id]
			if !ok {
				return nil, incoming.ErrUnknownVATCode
			}
			cid := code.ID
			line.VATCodeID, line.VATRateBasisPoints = &cid, code.RateBasisPoints
			line.SelfAssessed = vatreturn.SelfAssessed(code.Boxes)
		}
		out[i] = line
	}
	return out, nil
}

// Book fixes a complete draft.
func (s *Service) Book(ctx context.Context, id string) (*incoming.Document, error) {
	return s.change(ctx, id, "bookIncoming", func(ctx context.Context, d *incoming.Document) (events.ActionType, eventrecord.Data, error) {
		if err := d.Book(s.now().UTC()); err != nil {
			return events.ActionType{}, nil, err
		}
		if err := s.fixRate(ctx, d); err != nil {
			return events.ActionType{}, nil, err
		}
		if s.fields != nil {
			if err := s.fields.Check(ctx, customfields.IncomingDocument, d.ID, ""); err != nil {
				return events.ActionType{}, nil, err
			}
		}
		if err := s.learn(ctx, *d); err != nil {
			return events.ActionType{}, nil, err
		}
		if err := s.endLineChoice(ctx, d.ID); err != nil {
			return events.ActionType{}, nil, err
		}
		return events.IncomingDocumentBooked, eventrecord.Data{"kind": string(d.Kind), "gross_minor_units": d.Totals().Gross, "currency": d.Currency}, nil
	})
}

// Unbook takes a booked document without payments out of the books: it
// becomes a draft again, and posting reverses its entry on the event. A
// document whose entry, or own date, is in a closed year or filed VAT
// period is refused (ErrUnbookLocked: book a correction instead), except
// one dated before the books start with nothing journaled; so is one that
// fixed assets or a payment batch hang on. Delete takes drafts only.
func (s *Service) Unbook(ctx context.Context, id string) (*incoming.Document, error) {
	var out *incoming.Document
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		before := d.Status
		if err := d.Reopen(s.now().UTC()); err != nil {
			return err
		}
		if err := s.checkUnbook(ctx, *d); err != nil {
			return err
		}
		if err := s.repo.Update(ctx, d); err != nil {
			return err
		}
		if out, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingDocumentReopened, id, eventrecord.Data{"kind": string(d.Kind)},
			eventrecord.NewChanges().Set("status", string(before), string(d.Status)))
	})
	if err != nil {
		return nil, fmt.Errorf("unbookIncoming: %w", err)
	}
	return out, nil
}

// checkUnbook: the locks come with the dedupe deps (incoming.CheckLocked
// on the document as it was booked).
func (s *Service) checkUnbook(ctx context.Context, d incoming.Document) error {
	if err := s.repo.Held(ctx, d.ID); err != nil {
		return err
	}
	if s.dedupe == nil {
		return nil
	}
	d.Status = incoming.Booked
	if err := s.checkRemovable(ctx, d, nil); errors.Is(err, incoming.ErrMergeLocked) {
		return incoming.ErrUnbookLocked
	} else if err != nil {
		return err
	}
	return nil
}

func (s *Service) change(ctx context.Context, id, op string, f func(ctx context.Context, d *incoming.Document) (events.ActionType, eventrecord.Data, error)) (*incoming.Document, error) {
	var out *incoming.Document
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		action, data, err := f(ctx, d)
		if err != nil {
			return err
		}
		if err := s.repo.Update(ctx, d); err != nil {
			return err
		}
		if out, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, action, id, data)
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return out, nil
}

// Delete removes a draft and its own files. The file of a purchase
// order's receiving stays with the order.
func (s *Service) Delete(ctx context.Context, id string) error {
	var urls []string
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		urls, err = s.deleteDraft(ctx, *d)
		return err
	})
	if err != nil {
		return fmt.Errorf("deleteIncoming: %w", err)
	}
	for _, u := range urls {
		s.deleteFile(ctx, u)
	}
	return nil
}

// deleteDraft removes a draft in the transaction of ctx and returns the
// files to delete once it commits.
func (s *Service) deleteDraft(ctx context.Context, d incoming.Document) ([]string, error) {
	if d.Status != incoming.Draft {
		return nil, incoming.ErrNotDraft
	}
	var urls []string
	var own []incoming.Attachment
	for _, a := range d.Attachments {
		if !a.FromReceiving {
			urls = append(urls, a.URL)
			own = append(own, a)
		}
	}
	if err := s.repo.Delete(ctx, d.ID); err != nil {
		return nil, err
	}
	thumbs, err := s.forgetThumbnails(ctx, own)
	if err != nil {
		return nil, err
	}
	urls = append(urls, thumbs...)
	return urls, eventrecord.Record(ctx, s.outbox, events.IncomingDocumentDeleted, d.ID, eventrecord.Data{"kind": string(d.Kind)})
}

// Get reads one document.
func (s *Service) Get(ctx context.Context, id string) (*incoming.Document, error) {
	var out *incoming.Document
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) (err error) {
		out, err = s.repo.Get(ctx, id)
		return err
	})
	return out, err
}

// List reads documents, newest first, each marked when it may duplicate
// another of the shop's recent documents (the newest 500, at most).
func (s *Service) List(ctx context.Context, f incoming.Filter, state incoming.PaymentState) ([]Listed, error) {
	var out []Listed
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		list, err := s.repo.List(ctx, f)
		if err != nil {
			return err
		}
		recent, err := s.repo.List(ctx, incoming.Filter{})
		if err != nil {
			return err
		}
		not, err := s.notDuplicates(ctx)
		if err != nil {
			return err
		}
		shared, err := s.repo.Shared(ctx, filesOf(list, recent))
		if err != nil {
			return err
		}
		today := s.now().UTC()
		out = make([]Listed, 0, len(list))
		for _, d := range list {
			if state != incoming.StateNone && d.Settlement(today).State != state {
				continue
			}
			out = append(out, Listed{Document: d, PossibleDuplicate: len(apart(d.ID, incoming.Duplicates(d, recent, shared), not)) > 0})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listIncoming: %w", err)
	}
	return out, nil
}

// filesOf are the hashes of the documents' files, each once: what to count
// the documents holding them of (Repository.Shared), in one query.
func filesOf(lists ...[]incoming.Document) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range lists {
		for _, d := range l {
			for _, a := range d.Attachments {
				if a.SHA256 != "" && !seen[a.SHA256] {
					seen[a.SHA256] = true
					out = append(out, a.SHA256)
				}
			}
		}
	}
	return out
}

// Duplicates are the shop's documents that may be the same as this one.
func (s *Service) Duplicates(ctx context.Context, id string) ([]incoming.Duplicate, error) {
	var out []incoming.Duplicate
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		candidates, err := s.repo.Candidates(ctx, *d)
		if err != nil {
			return err
		}
		not, err := s.notDuplicates(ctx)
		if err != nil {
			return err
		}
		shared, err := s.repo.Shared(ctx, filesOf([]incoming.Document{*d}, candidates))
		if err != nil {
			return err
		}
		out = apart(d.ID, incoming.Duplicates(*d, candidates, shared), not)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("incomingDuplicates: %w", err)
	}
	return out, nil
}

// RecordPayment records a payment made by hand.
func (s *Service) RecordPayment(ctx context.Context, id string, in PaymentInput) (*incoming.Document, error) {
	var out *incoming.Document
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if found, err := s.recordedPayment(ctx, d, in); err != nil || found {
			out = d
			return err
		}
		today, err := shopday.Today(ctx, s.shop, s.now())
		if err != nil {
			return err
		}
		p, err := d.NewPayment(in.PaidOn, in.AmountMinor, in.Note, today)
		if err != nil {
			return err
		}
		p.CreatedAt, p.LedgerAccountID = today, in.LedgerAccountID
		out, err = s.addPayment(ctx, d, &p, in.Source, today)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("recordIncomingPayment: %w", err)
	}
	return out, nil
}

// AddPaymentInTx records p, a payment made elsewhere (banking, from a
// bank transaction), in the caller's transaction: the same rules and
// event as RecordPayment.
func (s *Service) AddPaymentInTx(ctx context.Context, p *incoming.Payment) error {
	d, err := s.repo.Get(ctx, p.DocumentID)
	if err != nil {
		return err
	}
	today, err := shopday.Today(ctx, s.shop, s.now())
	if err != nil {
		return err
	}
	_, err = s.addPayment(ctx, d, p, nil, today)
	return err
}

// addPayment stores p on d, keeps the id its source gave it, and records
// it as an event; it returns the document with it.
func (s *Service) addPayment(ctx context.Context, d *incoming.Document, p *incoming.Payment, source *dedupe.Ref, today time.Time) (*incoming.Document, error) {
	if err := s.repo.AddPayment(ctx, p); err != nil {
		return nil, err
	}
	if source != nil && s.payRefs != nil {
		if err := apppaydedupe.Keep(ctx, s.payRefs, paydedupe.OnIncoming, p.ID, *source); err != nil {
			return nil, err
		}
	}
	out, err := s.repo.Get(ctx, d.ID)
	if err != nil {
		return nil, err
	}
	return out, eventrecord.Record(ctx, s.outbox, events.IncomingPaymentRecorded, p.ID, eventrecord.Data{
		"document_id": d.ID, "amount_minor_units": p.AmountMinor, "currency": d.Currency,
		"paid_on": p.PaidOn.Format(time.DateOnly), "balance_minor_units": out.Settlement(today).Balance,
	})
}

// BookPaymentOn books a payment that waits for its bank transaction on the
// account it was paid from instead: no bank transaction will come.
func (s *Service) BookPaymentOn(ctx context.Context, id, paymentID, accountID string) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		for _, p := range d.Payments {
			if p.ID != paymentID {
				continue
			}
			if !p.Waiting() {
				return incoming.ErrPaymentBooked
			}
			p.LedgerAccountID = &accountID
			return s.bookPayment(ctx, p)
		}
		return incoming.ErrPaymentNotFound
	})
	if err != nil {
		return fmt.Errorf("bookIncomingPaymentOn: %w", err)
	}
	return nil
}

// BookPaymentInTx books p, a payment that waited for its bank transaction,
// on the transaction p now names (p.BankTransactionID, p.BankLink), in the
// caller's transaction: how banking matches a waiting payment, with the
// same event as BookPaymentOn. The caller found p waiting.
func (s *Service) BookPaymentInTx(ctx context.Context, p incoming.Payment) error {
	return s.bookPayment(ctx, p)
}

// bookPayment stores where waiting payment p went (a bank transaction or
// a ledger account) and records it as an event.
func (s *Service) bookPayment(ctx context.Context, p incoming.Payment) error {
	if err := s.repo.BookPayment(ctx, p); err != nil {
		return err
	}
	data := eventrecord.Data{"document_id": p.DocumentID}
	switch {
	case p.BankTransactionID != nil:
		data["bank_transaction_id"] = *p.BankTransactionID
	case p.LedgerAccountID != nil:
		data["ledger_account_id"] = *p.LedgerAccountID
	}
	return eventrecord.Record(ctx, s.outbox, events.IncomingPaymentBooked, p.ID, data)
}

// FillCategories gives the lines of a document that have no category the
// one accounts names for their position (booked or not), and returns how
// many changed; the books post the document again.
func (s *Service) FillCategories(ctx context.Context, id string, accounts map[int]string) (int, error) {
	n := 0
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if n = d.FillCategories(accounts, s.now().UTC()); n == 0 {
			return nil
		}
		if err := s.repo.Update(ctx, d); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingDocumentRecategorised, id, eventrecord.Data{"lines": n})
	})
	if err != nil {
		return 0, fmt.Errorf("fillIncomingCategories: %w", err)
	}
	return n, nil
}

// DeletePayment removes a payment recorded by mistake.
func (s *Service) DeletePayment(ctx context.Context, id, paymentID string) (*incoming.Document, error) {
	var out *incoming.Document
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.deletePayment(ctx, id, paymentID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("deleteIncomingPayment: %w", err)
	}
	return out, nil
}

// DeletePaymentInTx is DeletePayment in the caller's transaction: how
// banking deletes the payment a bank match made when it is unlinked.
func (s *Service) DeletePaymentInTx(ctx context.Context, id, paymentID string) error {
	_, err := s.deletePayment(ctx, id, paymentID)
	return err
}

func (s *Service) deletePayment(ctx context.Context, id, paymentID string) (*incoming.Document, error) {
	d, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	var amount int64
	var bankTx *string
	found := false
	for _, p := range d.Payments {
		if p.ID == paymentID {
			amount, bankTx, found = p.AmountMinor, p.BankTransactionID, true
		}
	}
	if !found {
		return nil, incoming.ErrPaymentNotFound
	}
	if err := s.repo.DeletePayment(ctx, id, paymentID); err != nil {
		return nil, err
	}
	out, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	data := eventrecord.Data{"document_id": id, "amount_minor_units": amount}
	if bankTx != nil {
		data["bank_transaction_id"] = *bankTx
	}
	return out, eventrecord.Record(ctx, s.outbox, events.IncomingPaymentDeleted, paymentID, data)
}

// AddAttachment attaches a file to a draft.
func (s *Service) AddAttachment(ctx context.Context, id string, u Upload) (*incoming.Document, error) {
	if err := s.draftExists(ctx, id); err != nil {
		return nil, fmt.Errorf("addIncomingAttachment: %w", err)
	}
	files, err := s.store(ctx, []Upload{u})
	if err != nil {
		return nil, fmt.Errorf("addIncomingAttachment: %w", err)
	}
	var out *incoming.Document
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if d.Status != incoming.Draft {
			return incoming.ErrNotDraft
		}
		a := files[0].att
		a.DocumentID, a.CreatedAt = id, s.now().UTC()
		if err := s.repo.AddAttachment(ctx, &a); err != nil {
			return err
		}
		if out, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		if err := s.requestRead(ctx, *out, false, true); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingAttachmentAdded, a.ID, eventrecord.Data{"document_id": id, "content_type": a.ContentType, "size_bytes": a.SizeBytes})
	})
	if err != nil {
		s.drop(ctx, files)
		return nil, fmt.Errorf("addIncomingAttachment: %w", err)
	}
	return out, nil
}

func (s *Service) draftExists(ctx context.Context, id string) error {
	return tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if d.Status != incoming.Draft {
			return incoming.ErrNotDraft
		}
		return nil
	})
}

// DeleteAttachment removes one of a draft's own files.
func (s *Service) DeleteAttachment(ctx context.Context, id, attachmentID string) (*incoming.Document, error) {
	var out *incoming.Document
	var urls []string
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if d.Status != incoming.Draft {
			return incoming.ErrNotDraft
		}
		a, err := attachment(*d, attachmentID)
		if err != nil {
			return err
		}
		if a.FromReceiving {
			return incoming.ErrAttachmentFromOrder
		}
		urls = []string{a.URL}
		if err := s.repo.DeleteAttachment(ctx, id, attachmentID); err != nil {
			return err
		}
		thumbs, err := s.forgetThumbnails(ctx, []incoming.Attachment{a})
		if err != nil {
			return err
		}
		urls = append(urls, thumbs...)
		if out, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingAttachmentDeleted, attachmentID, eventrecord.Data{"document_id": id})
	})
	if err != nil {
		return nil, fmt.Errorf("deleteIncomingAttachment: %w", err)
	}
	for _, u := range urls {
		s.deleteFile(ctx, u)
	}
	return out, nil
}

// Attachment reads a file of a document back, named to download
// (incoming.DownloadName).
func (s *Service) Attachment(ctx context.Context, id, attachmentID string) (*File, error) {
	var a incoming.Attachment
	name := ""
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		a, err = attachment(*d, attachmentID)
		name = incoming.DownloadName(*d, a)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("incomingAttachment: %w", err)
	}
	rc, err := s.files.Get(ctx, a.URL)
	if err != nil {
		return nil, fmt.Errorf("incomingAttachment: %w", err)
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, incoming.MaxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("incomingAttachment: %w", err)
	}
	ct := a.ContentType
	if ct == "" {
		ct = Sniff(data)
	}
	return &File{Name: name, ContentType: incoming.BaseType(ct), Data: data}, nil
}

func attachment(d incoming.Document, id string) (incoming.Attachment, error) {
	for _, a := range d.Attachments {
		if a.ID == id {
			return a, nil
		}
	}
	return incoming.Attachment{}, incoming.ErrAttachmentNotFound
}

// Sniff is a file's content type, read from its bytes; XML without a
// declaration reads as XML too.
func Sniff(data []byte) string {
	ct := http.DetectContentType(data)
	if incoming.BaseType(ct) == "text/plain" && bytes.HasPrefix(bytes.TrimLeft(data, " \t\r\n\xef\xbb\xbf"), []byte("<")) {
		return "application/xml"
	}
	return ct
}

// cleanName keeps a file name's last part, without control characters.
func cleanName(name string) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" {
		return "document"
	}
	if len(name) > 200 {
		name = name[:200]
	}
	return name
}

func nonEmpty(id *string) *string {
	if id == nil || strings.TrimSpace(*id) == "" {
		return nil
	}
	v := strings.TrimSpace(*id)
	return &v
}

func firstOf(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

// IsNotFound reports a missing document, payment or file.
func IsNotFound(err error) bool {
	return errors.Is(err, incoming.ErrNotFound) || errors.Is(err, incoming.ErrPaymentNotFound) || errors.Is(err, incoming.ErrAttachmentNotFound)
}
