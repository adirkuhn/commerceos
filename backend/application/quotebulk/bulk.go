// Package quotebulk runs one action over a selection of quotes: send them
// or mark them sent, make drafts final, delete drafts, or gather their
// PDFs. Each quote is handled on its own (its own transaction, its own
// events, as the single action does); one that cannot be handled is
// reported with why, and the rest go on.
package quotebulk

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/bulkzip"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/bulk"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/sendstate"
	"github.com/adirkuhn/commerceos/domain/quotes"
)

type (
	quoteGetter interface {
		Execute(ctx context.Context, id string) (*quotes.Quote, error)
	}
	quoteDeleter interface {
		Execute(ctx context.Context, id string) error
	}
	documentService interface {
		DocumentEmail(ctx context.Context, kind appdocuments.SendKind, id string) (*appdocuments.DocumentEmail, error)
		SendDocument(ctx context.Context, kind appdocuments.SendKind, id string, in docsend.Request) (*docsend.Send, error)
		QuotePDF(ctx context.Context, id string) (*appdocuments.File, error)
	}
)

// Service runs bulk actions over quotes.
type Service struct {
	get      quoteGetter
	finalise quoteGetter
	delete   quoteDeleter
	docs     documentService
	now      func() time.Time
}

func New(get, finalise quoteGetter, del quoteDeleter, docs documentService) *Service {
	return &Service{get: get, finalise: finalise, delete: del, docs: docs, now: time.Now}
}

// WithClock sets what today is, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// Send emails each quote to its customer's address with the standard
// email in the quote's language. With finaliseDrafts a draft is made final
// first; without it a draft is reported. A quote without an address is
// left out. key is the run's idempotency key: a repeat of the same run
// sends each quote once (optional).
func (s *Service) Send(ctx context.Context, ids []string, finaliseDrafts bool, key string) ([]bulk.Outcome, error) {
	return bulk.Each(ids, func(id string) error {
		if err := s.finaliseIfDraft(ctx, id, finaliseDrafts); err != nil {
			return err
		}
		email, err := s.docs.DocumentEmail(ctx, appdocuments.SendQuote, id)
		if err != nil {
			return err
		}
		if len(email.To) == 0 {
			return bulk.ErrNoEmail
		}
		_, err = s.docs.SendDocument(ctx, appdocuments.SendQuote, id, docsend.Request{Method: docsend.Email,
			Recipients: email.To, Subject: email.Subject, Body: email.Body, IdempotencyKey: sendstate.KeyFor(key, id)})
		return err
	})
}

// MarkSent records each quote as sent by the shop itself; key as in Send.
func (s *Service) MarkSent(ctx context.Context, ids []string, finaliseDrafts bool, key string) ([]bulk.Outcome, error) {
	return bulk.Each(ids, func(id string) error {
		if err := s.finaliseIfDraft(ctx, id, finaliseDrafts); err != nil {
			return err
		}
		_, err := s.docs.SendDocument(ctx, appdocuments.SendQuote, id, docsend.Request{Method: docsend.Manual, IdempotencyKey: sendstate.KeyFor(key, id)})
		return err
	})
}

// Finalise makes each draft final under the shop's next number; a final
// quote is reported.
func (s *Service) Finalise(ctx context.Context, ids []string) ([]bulk.Outcome, error) {
	return bulk.Each(ids, func(id string) error {
		_, err := s.finalise.Execute(ctx, id)
		return err
	})
}

// Delete deletes the drafts; final quotes are kept.
func (s *Service) Delete(ctx context.Context, ids []string) ([]bulk.Outcome, error) {
	return bulk.Each(ids, func(id string) error {
		q, err := s.get.Execute(ctx, id)
		if err != nil {
			return err
		}
		if !q.IsDraft() {
			return bulk.ErrNotDraft
		}
		return s.delete.Execute(ctx, id)
	})
}

// PDFs is the quotes' PDFs in one zip file. Quotes that could not be
// printed are reported and left out; when none could, there is no file.
func (s *Service) PDFs(ctx context.Context, ids []string) (*appdocuments.File, []bulk.Outcome, error) {
	data, outcomes, err := bulkzip.Zip(ids, func(id string) (*bulkzip.File, error) {
		f, err := s.docs.QuotePDF(ctx, id)
		if err != nil {
			return nil, err
		}
		return &bulkzip.File{Name: f.Name, Data: f.Data}, nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("quotePDFs: %w", err)
	}
	if data == nil {
		return nil, outcomes, nil
	}
	return &appdocuments.File{Name: fmt.Sprintf("quotes-%s.zip", s.now().Format("2006-01-02")), Data: data}, outcomes, nil
}

func (s *Service) finaliseIfDraft(ctx context.Context, id string, finalise bool) error {
	q, err := s.get.Execute(ctx, id)
	if err != nil {
		return err
	}
	if !q.IsDraft() {
		return nil
	}
	if !finalise {
		return quotes.ErrQuoteIsDraft
	}
	_, err = s.finalise.Execute(ctx, id)
	return err
}
