// Package orderbulk runs one action over a selection of sales orders:
// email their confirmations or mark them sent, or gather the
// confirmations' PDFs. Each order is handled on its own; one that cannot
// be is reported with why, and the rest go on. (Changing their status at
// once is application/oms's BulkUpdateSalesOrdersUseCase.)
package orderbulk

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/bulkzip"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/bulk"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/sendstate"
)

type documentService interface {
	DocumentEmail(ctx context.Context, kind appdocuments.SendKind, id string) (*appdocuments.DocumentEmail, error)
	SendDocument(ctx context.Context, kind appdocuments.SendKind, id string, in docsend.Request) (*docsend.Send, error)
	OrderPDF(ctx context.Context, id string) (*appdocuments.File, error)
}

// Service runs bulk actions over sales orders.
type Service struct {
	docs documentService
	now  func() time.Time
}

func New(docs documentService) *Service { return &Service{docs: docs, now: time.Now} }

// WithClock sets what today is, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// Send emails each order's confirmation to its billing address with the
// standard email in the customer's language; an order without an address
// is left out. key is the run's idempotency key: a repeat of the same run
// sends each confirmation once (optional).
func (s *Service) Send(ctx context.Context, ids []string, key string) ([]bulk.Outcome, error) {
	return bulk.Each(ids, func(id string) error {
		email, err := s.docs.DocumentEmail(ctx, appdocuments.SendOrder, id)
		if err != nil {
			return err
		}
		if len(email.To) == 0 {
			return bulk.ErrNoEmail
		}
		_, err = s.docs.SendDocument(ctx, appdocuments.SendOrder, id, docsend.Request{Method: docsend.Email,
			Recipients: email.To, Subject: email.Subject, Body: email.Body, IdempotencyKey: sendstate.KeyFor(key, id)})
		return err
	})
}

// MarkSent records each order's confirmation as sent by the shop itself;
// key as in Send.
func (s *Service) MarkSent(ctx context.Context, ids []string, key string) ([]bulk.Outcome, error) {
	return bulk.Each(ids, func(id string) error {
		_, err := s.docs.SendDocument(ctx, appdocuments.SendOrder, id, docsend.Request{Method: docsend.Manual, IdempotencyKey: sendstate.KeyFor(key, id)})
		return err
	})
}

// PDFs is the order confirmations in one zip file. Orders that could not
// be printed are reported and left out; when none could, there is no file.
func (s *Service) PDFs(ctx context.Context, ids []string) (*appdocuments.File, []bulk.Outcome, error) {
	data, outcomes, err := bulkzip.Zip(ids, func(id string) (*bulkzip.File, error) {
		f, err := s.docs.OrderPDF(ctx, id)
		if err != nil {
			return nil, err
		}
		return &bulkzip.File{Name: f.Name, Data: f.Data}, nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("orderPDFs: %w", err)
	}
	if data == nil {
		return nil, outcomes, nil
	}
	return &appdocuments.File{Name: fmt.Sprintf("orders-%s.zip", s.now().Format("2006-01-02")), Data: data}, outcomes, nil
}
