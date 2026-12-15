package paydedupe

import (
	"context"
	"fmt"
	"sort"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ErrPaymentNotFound: a payment named is not one of the document's.
var ErrPaymentNotFound = errs.New("PAYMENT_MERGE_NOT_FOUND", "the payment is not one of the document's")

// suspectLimit caps how many documents the list judges: a shop with more
// payments recorded twice clears the first ones first.
const suspectLimit = 200

// Invoices reads sales invoices with their payments.
type Invoices interface {
	Get(ctx context.Context, id string) (*invoices.Invoice, error)
}

// Incoming reads incoming documents with their payments.
type Incoming interface {
	Get(ctx context.Context, id string) (*incoming.Document, error)
}

// Locks reads how far the books are locked.
type Locks interface {
	Lock(ctx context.Context) (periods.Lock, error)
}

// Deps are the service's ports.
type Deps struct {
	DB       *gorm.DB
	Store    paydedupe.Store
	Invoices Invoices
	Incoming Incoming
	Locks    Locks
	Outbox   eventrecord.Enqueuer
	Now      func() time.Time
}

// Service lists the payments recorded twice and removes one on the
// shop's click.
type Service struct{ d Deps }

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}
}

// Document is a document with payments as the list shows it.
type Document struct {
	Kind     paydedupe.Kind
	ID       string
	Number   string
	Party    string
	Currency string
	Owed     int64
	Paid     int64
	// Payments are its payments, their refs read.
	Payments []paydedupe.Payment
	payable  bool
}

// Pair is a payment recorded twice on Document.
type Pair struct {
	Document Document
	paydedupe.Pair
}

func (s *Service) document(ctx context.Context, kind paydedupe.Kind, id string) (Document, error) {
	today := s.d.Now().UTC()
	var d Document
	switch kind {
	case paydedupe.OnInvoice:
		inv, err := s.d.Invoices.Get(ctx, id)
		if err != nil {
			return d, err
		}
		st := inv.Settlement(today)
		d = Document{Kind: kind, ID: inv.ID, Number: inv.Number, Party: inv.BillTo.Name, Currency: inv.Currency,
			Owed: st.Gross + st.Credited, Paid: st.Paid, payable: inv.Status == invoices.Issued && !inv.IsCreditNote()}
		for _, p := range inv.Payments {
			d.Payments = append(d.Payments, paydedupe.Payment{ID: p.ID, DocumentID: p.InvoiceID, PaidOn: p.PaidOn, AmountMinor: p.AmountMinor,
				BankTransactionID: p.BankTransactionID, LedgerAccountID: p.LedgerAccountID, CreatedAt: p.CreatedAt})
		}
	case paydedupe.OnIncoming:
		doc, err := s.d.Incoming.Get(ctx, id)
		if err != nil {
			return d, err
		}
		st := doc.Settlement(today)
		d = Document{Kind: kind, ID: doc.ID, Number: doc.Reference, Party: doc.SupplierName, Currency: doc.Currency,
			Owed: st.Gross, Paid: st.Paid, payable: doc.Status == incoming.Booked && doc.Kind.Payable()}
		for _, p := range doc.Payments {
			d.Payments = append(d.Payments, paydedupe.Payment{ID: p.ID, DocumentID: p.DocumentID, PaidOn: p.PaidOn, AmountMinor: p.AmountMinor,
				BankTransactionID: p.BankTransactionID, LedgerAccountID: p.LedgerAccountID, CreatedAt: p.CreatedAt})
		}
	default:
		return d, fmt.Errorf("paydedupe: unknown kind %q", kind)
	}
	if len(d.Payments) == 0 {
		return d, nil
	}
	ids := make([]string, len(d.Payments))
	for i, p := range d.Payments {
		ids[i] = p.ID
	}
	refs, err := s.d.Store.RefsOf(ctx, kind.Entity(), ids)
	if err != nil {
		return d, err
	}
	for i := range d.Payments {
		d.Payments[i].Refs = refs[d.Payments[i].ID]
	}
	return d, nil
}

func (s *Service) pairs(ctx context.Context, kind paydedupe.Kind, id string) ([]Pair, error) {
	d, err := s.document(ctx, kind, id)
	if err != nil || !d.payable {
		return nil, err
	}
	var out []Pair
	for _, p := range paydedupe.Suspected(d.Owed, d.Paid, d.Payments) {
		out = append(out, Pair{Document: d, Pair: p})
	}
	return out, nil
}

// Suspected lists the payments recorded twice on sales invoices and
// incoming documents (paydedupe.Suspected); read-only. The newest
// payments first.
func (s *Service) Suspected(ctx context.Context) ([]Pair, error) {
	var out []Pair
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		for _, kind := range []paydedupe.Kind{paydedupe.OnInvoice, paydedupe.OnIncoming} {
			ids, err := s.d.Store.Suspects(ctx, kind, suspectLimit)
			if err != nil {
				return err
			}
			for _, id := range ids {
				got, err := s.pairs(ctx, kind, id)
				if err != nil {
					return err
				}
				out = append(out, got...)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listPaymentDuplicates: %w", err)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Keep.PaidOn.After(out[j].Keep.PaidOn) })
	return out, nil
}

// ForDocument lists the payments recorded twice on one document.
func (s *Service) ForDocument(ctx context.Context, kind paydedupe.Kind, id string) ([]Pair, error) {
	var out []Pair
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) (err error) {
		out, err = s.pairs(ctx, kind, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listDocumentPaymentDuplicates: %w", err)
	}
	return out, nil
}

// Merge removes the payment dropID of the document as the one keepID
// recorded twice, on the shop's click (paydedupe.CheckMerge: the same
// payment, the document overpaid by it, the one matched with the bank
// kept). Its source ids move onto keepID. The journal is never edited:
// the deleted event makes the posting consumer reverse dropID's entry.
// Refused when dropID is booked in a locked period.
func (s *Service) Merge(ctx context.Context, kind paydedupe.Kind, documentID, keepID, dropID string) error {
	if keepID == dropID {
		return fmt.Errorf("mergePayments: %w", paydedupe.ErrMergeSame)
	}
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		d, err := s.document(ctx, kind, documentID)
		if err != nil {
			return err
		}
		var keep, drop *paydedupe.Payment
		for i := range d.Payments {
			switch d.Payments[i].ID {
			case keepID:
				keep = &d.Payments[i]
			case dropID:
				drop = &d.Payments[i]
			}
		}
		if keep == nil || drop == nil {
			return ErrPaymentNotFound
		}
		if err := paydedupe.CheckMerge(*keep, *drop, d.Owed, d.Paid); err != nil {
			return err
		}
		if err := s.checkLocked(ctx, kind, *drop); err != nil {
			return err
		}
		if err := s.d.Store.Remove(ctx, kind, keep.ID, drop.ID); err != nil {
			return err
		}
		return s.record(ctx, d, *keep, *drop)
	})
	if err != nil {
		return fmt.Errorf("mergePayments: %w", err)
	}
	return nil
}

func (s *Service) checkLocked(ctx context.Context, kind paydedupe.Kind, drop paydedupe.Payment) error {
	t := posting.InvoicePayment
	if kind == paydedupe.OnIncoming {
		t = posting.IncomingPayment
	}
	sources := []string{string(t) + ":" + drop.ID}
	if drop.BankTransactionID != nil {
		sources = append(sources, string(posting.BankTransaction)+":"+*drop.BankTransactionID)
	}
	booked, err := s.d.Store.BookedOn(ctx, sources)
	if err != nil {
		return err
	}
	lock, err := s.d.Locks.Lock(ctx)
	if err != nil {
		return err
	}
	for _, on := range booked {
		if lock.Locked(on) {
			return paydedupe.ErrMergeLocked
		}
	}
	return nil
}

func (s *Service) record(ctx context.Context, d Document, keep, drop paydedupe.Payment) error {
	deleted, merged, docKey := events.InvoicePaymentDeleted, events.InvoicePaymentMerged, "invoice_id"
	if d.Kind == paydedupe.OnIncoming {
		deleted, merged, docKey = events.IncomingPaymentDeleted, events.IncomingPaymentMerged, "document_id"
	}
	data := eventrecord.Data{docKey: d.ID, "amount_minor_units": drop.AmountMinor, "merged_into": keep.ID,
		"balance_minor_units": d.Owed - d.Paid + drop.AmountMinor}
	if drop.BankTransactionID != nil {
		data["bank_transaction_id"] = *drop.BankTransactionID
	}
	if err := eventrecord.Record(ctx, s.d.Outbox, deleted, drop.ID, data); err != nil {
		return err
	}
	return eventrecord.Record(ctx, s.d.Outbox, merged, keep.ID, eventrecord.Data{docKey: d.ID, "merged_id": drop.ID})
}
