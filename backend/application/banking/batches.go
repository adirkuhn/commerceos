package banking

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/sepa"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Company is what supplier payments need of the shop: the name its bank
// account is held in.
type Company interface {
	Get(ctx context.Context) (*settings.CompanyProfile, error)
}

// WithBatches gives the service supplier payment batches.
func (s *Service) WithBatches(b banking.BatchRepository, company Company) *Service {
	s.batches, s.company = b, company
	return s
}

// File is a payment batch's SEPA file.
type File struct {
	Name string
	Data []byte
}

// Payables are the booked purchase invoices and receipts with money still
// to pay, with where to pay them; ids narrows them down (nil for all).
func (s *Service) Payables(ctx context.Context, ids []string) ([]banking.Payee, error) {
	var out []banking.Payee
	err := s.run(ctx, "listBankPayables", func(ctx context.Context) error {
		payees, err := s.payees(ctx, ids)
		if err != nil {
			return err
		}
		for _, p := range payees {
			if p.Payable && p.OpenMinor > 0 {
				out = append(out, p)
			}
		}
		return nil
	})
	return out, err
}

// payees reads what a batch needs of the documents, in list order.
func (s *Service) payees(ctx context.Context, ids []string) ([]banking.Payee, error) {
	var docs []incoming.Document
	if ids == nil {
		list, err := s.incoming.List(ctx, incoming.Filter{Status: incoming.Booked})
		if err != nil {
			return nil, err
		}
		docs = list
	} else {
		for _, id := range ids {
			d, err := s.incoming.Get(ctx, id)
			if err != nil {
				continue
			}
			docs = append(docs, *d)
		}
	}
	var supplierIDs, docIDs []string
	for _, d := range docs {
		docIDs = append(docIDs, d.ID)
		if d.SupplierID != nil {
			supplierIDs = append(supplierIDs, *d.SupplierID)
		}
	}
	bank, err := s.batches.SupplierBankDetails(ctx, supplierIDs)
	if err != nil {
		return nil, err
	}
	open, err := s.batches.OpenItems(ctx, docIDs)
	if err != nil {
		return nil, err
	}
	inBatch := map[string]*banking.OpenBatchItem{}
	for i, it := range open {
		if inBatch[it.DocumentID] == nil {
			inBatch[it.DocumentID] = &open[i]
		}
	}
	today := s.now().UTC()
	out := make([]banking.Payee, 0, len(docs))
	for _, d := range docs {
		// A credit note is money to receive, never paid out in a batch.
		payable := d.Status == incoming.Booked && d.Kind.Payable() && d.Kind.Sign() > 0
		p := banking.Payee{DocumentID: d.ID, Reference: d.Reference, SupplierName: d.SupplierName, OpenMinor: d.Settlement(today).Balance,
			Currency: d.Currency, DueDate: d.DueDate, Payable: payable, InOpenBatch: inBatch[d.ID] != nil, Batch: inBatch[d.ID]}
		if d.SupplierID != nil {
			b := bank[*d.SupplierID]
			p.IBAN, p.BIC = b.IBAN, b.BIC
			if strings.TrimSpace(b.Name) != "" {
				p.SupplierName = b.Name
			}
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *Service) newBatch(ctx context.Context, in banking.BatchInput) (*banking.PaymentBatch, []banking.ItemProblem, error) {
	a, err := s.repo.GetAccount(ctx, in.AccountID)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]string, len(in.Items))
	for i, it := range in.Items {
		ids[i] = it.DocumentID
	}
	list, err := s.payees(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	payees := make(map[string]banking.Payee, len(list))
	for _, p := range list {
		payees[p.DocumentID] = p
	}
	return banking.NewBatch(tenant.IDFromContext(ctx), a.Account, in, payees, s.now().UTC())
}

// CheckBatch tells, without saving anything, which documents could not
// be paid in the batch asked for.
func (s *Service) CheckBatch(ctx context.Context, in banking.BatchInput) ([]banking.ItemProblem, error) {
	if in.Method == banking.MethodRevolut {
		if _, err := s.revolutPayer(ctx, in.AccountID); err != nil {
			return nil, err
		}
	}
	var out []banking.ItemProblem
	err := s.run(ctx, "checkBankPaymentBatch", func(ctx context.Context) error {
		_, problems, err := s.newBatch(ctx, in)
		out = problems
		if len(problems) > 0 {
			return nil
		}
		return err
	})
	return out, err
}

// CreateBatch makes a draft payment batch; one paid through Revolut is put
// in Revolut as a payment draft at once (sendToRevolut). When a document
// cannot be paid it is refused with ErrBatchItemsInvalid and the problems
// per document.
func (s *Service) CreateBatch(ctx context.Context, in banking.BatchInput) (*banking.PaymentBatch, []banking.ItemProblem, error) {
	if in.Method == banking.MethodRevolut {
		return s.sendToRevolut(ctx, in)
	}
	return s.createBatch(ctx, in)
}

func (s *Service) createBatch(ctx context.Context, in banking.BatchInput) (*banking.PaymentBatch, []banking.ItemProblem, error) {
	var out *banking.PaymentBatch
	var problems []banking.ItemProblem
	err := s.run(ctx, "createBankPaymentBatch", func(ctx context.Context) error {
		b, p, err := s.newBatch(ctx, in)
		if err != nil {
			problems = p
			return err
		}
		if u := tenant.UserIDFromContext(ctx); u != "" {
			b.CreatedBy = &u
		}
		b.CreatedAt = s.now().UTC()
		if err := s.batches.CreateBatch(ctx, b); err != nil {
			return err
		}
		out = b
		return eventrecord.Record(ctx, s.outbox, events.BankPaymentBatchCreated, b.ID, eventrecord.Data{
			"account_id": b.AccountID, "execution_date": b.ExecutionDate.Format(time.DateOnly),
			"items": len(b.Items), "total_minor_units": b.Total(), "method": string(b.Method),
		})
	})
	return out, problems, err
}

func (s *Service) GetBatch(ctx context.Context, id string) (*banking.PaymentBatch, error) {
	var out *banking.PaymentBatch
	err := s.run(ctx, "getBankPaymentBatch", func(ctx context.Context) error {
		var err error
		out, err = s.batches.GetBatch(ctx, id)
		return err
	})
	return out, err
}

func (s *Service) ListBatches(ctx context.Context) ([]banking.PaymentBatch, error) {
	var out []banking.PaymentBatch
	err := s.run(ctx, "listBankPaymentBatches", func(ctx context.Context) error {
		var err error
		out, err = s.batches.ListBatches(ctx)
		return err
	})
	return out, err
}

// DeleteBatch deletes a batch none of whose payments are matched yet; its
// documents can be paid again.
func (s *Service) DeleteBatch(ctx context.Context, id string) error {
	return s.run(ctx, "deleteBankPaymentBatch", func(ctx context.Context) error {
		b, err := s.batches.GetBatch(ctx, id)
		if err != nil {
			return err
		}
		if err := b.CanDelete(); err != nil {
			return err
		}
		if err := s.batches.DeleteBatch(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankPaymentBatchDeleted, id, eventrecord.Data{})
	})
}

// ExportBatch writes the batch's SEPA file; the first download makes it
// no longer a draft.
func (s *Service) ExportBatch(ctx context.Context, id string) (*File, error) {
	var out *File
	err := s.run(ctx, "exportBankPaymentBatch", func(ctx context.Context) error {
		b, err := s.batches.GetBatch(ctx, id)
		if err != nil {
			return err
		}
		if err := b.CanExport(); err != nil {
			return err
		}
		a, err := s.repo.GetAccount(ctx, b.AccountID)
		if err != nil {
			return err
		}
		if err := banking.CheckBatchAccount(a.Account); err != nil {
			return err
		}
		profile, err := s.company.Get(ctx)
		if err != nil {
			return err
		}
		name := strings.TrimSpace(profile.BankAccountName)
		if name == "" {
			name = strings.TrimSpace(profile.LegalName)
		}
		if name == "" {
			return banking.ErrBatchNoCompanyName
		}
		now := s.now().UTC()
		data, err := sepa.Write(b.SEPA(name, a.Account, now))
		if err != nil {
			return err
		}
		first := b.ExportedAt == nil
		if first {
			if err := s.batches.MarkExported(ctx, id, now); err != nil {
				return err
			}
		}
		out = &File{Name: "payments-" + b.ExecutionDate.Format(time.DateOnly) + ".xml", Data: data}
		return eventrecord.Record(ctx, s.outbox, events.BankPaymentBatchExported, id, eventrecord.Data{
			"items": len(b.Items), "total_minor_units": b.Total(), "first": first,
		})
	})
	return out, err
}

// MatchBatch matches one debit with every open payment of a downloaded
// batch: each document gets its payment, pointing at its batch item.
func (s *Service) MatchBatch(ctx context.Context, transactionID, batchID string) (*Matches, error) {
	var out *Matches
	err := s.run(ctx, "matchBankPaymentBatch", func(ctx context.Context) error {
		t, err := s.match.LockTransaction(ctx, transactionID)
		if err != nil {
			return err
		}
		b, err := s.batches.GetBatch(ctx, batchID)
		if err != nil {
			return err
		}
		switch {
		case b.Status() == banking.BatchDraft:
			return banking.ErrBatchNotExported
		case t.OpenMinor() >= 0 || b.OpenMinor() != -t.OpenMinor():
			return banking.ErrBatchAmountDiffers
		}
		cur := *t
		items := b.OpenItems()
		for _, it := range items {
			itemID := it.ID
			if err := s.payIncoming(ctx, cur, it.DocumentID, it.Open(), banking.ViaManual, &itemID); err != nil {
				return err
			}
			cur.LinkedMinor -= it.Open()
		}
		if err := eventrecord.Record(ctx, s.outbox, events.BankPaymentBatchMatched, b.ID, eventrecord.Data{
			"transaction_id": t.ID, "items": len(items), "amount_minor_units": t.OpenMinor(),
		}); err != nil {
			return err
		}
		out, err = s.matches(ctx, transactionID)
		return err
	})
	return out, err
}
