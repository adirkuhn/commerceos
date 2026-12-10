package posting

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// problemRecorder keeps posting problems (Index).
type problemRecorder interface {
	RecordProblem(ctx context.Context, t posting.SourceType, id, code string, at time.Time) (*Problem, error)
}

// OrderProblems lists a sales order among the posting problems, in the
// caller's transaction: an order coming in with a line that got no VAT
// code (application/tax.OrderProblems).
type OrderProblems struct {
	index  problemRecorder
	outbox eventrecord.Enqueuer
	now    func() time.Time
}

func NewOrderProblems(index problemRecorder, outbox eventrecord.Enqueuer, now func() time.Time) *OrderProblems {
	if now == nil {
		now = time.Now
	}
	return &OrderProblems{index: index, outbox: outbox, now: now}
}

func (o *OrderProblems) Record(ctx context.Context, orderID, code string) error {
	p, err := o.index.RecordProblem(ctx, posting.SalesOrder, orderID, code, o.now().UTC())
	if err != nil {
		return fmt.Errorf("orderProblems: %w", err)
	}
	return eventrecord.Record(ctx, o.outbox, events.PostingFailed, orderID,
		eventrecord.Data{"source_type": string(posting.SalesOrder), "code": code, "attempts": p.Attempts})
}

// OrderVATCodes gives an order's lines without a VAT code one, in the
// caller's transaction, and says how many are still without
// (application/tax.FillOrderVATCodes).
type OrderVATCodes interface {
	FillMissing(ctx context.Context, orderID string) (int, error)
}

// WithOrderVATCodes lets trying a sales order's problem again code its
// lines; without it such a problem only counts another attempt.
func (s *Service) WithOrderVATCodes(c OrderVATCodes) *Service {
	s.orderCodes = c
	return s
}

// retryOrder codes what lines it can; the problem goes once none is left.
func (s *Service) retryOrder(ctx context.Context, p *Problem) error {
	return tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		left := 1
		if s.orderCodes != nil {
			var err error
			if left, err = s.orderCodes.FillMissing(ctx, p.SourceID); err != nil {
				return err
			}
		}
		if left == 0 {
			return s.d.Index.ClearProblem(ctx, posting.SalesOrder, p.SourceID)
		}
		_, err := s.d.Index.RecordProblem(ctx, posting.SalesOrder, p.SourceID, p.Code, s.d.Now().UTC())
		return err
	})
}
