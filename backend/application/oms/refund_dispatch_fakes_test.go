package oms_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/outbox"
)

// Fakes for the refund dispatch: a refund store that holds claims as the
// database does, and a fake channel that keeps its own record of the money
// it paid back -- each test checks the money that left the channel, not
// only what CommerceOS saved. Made-up data only.

type fakeRefundStore struct {
	mu       sync.Mutex
	refunds  map[string]*omsDomain.SalesOrderRefund
	okSaves  int // SaveDispatch succeeds this many times first, then
	failSave int // fails this many times (the database fails)
}

func newFakeRefundStore(rs ...omsDomain.SalesOrderRefund) *fakeRefundStore {
	s := &fakeRefundStore{refunds: map[string]*omsDomain.SalesOrderRefund{}}
	for _, r := range rs {
		r := r
		s.refunds[r.ID] = &r
	}
	return s
}

func (s *fakeRefundStore) get(id string) omsDomain.SalesOrderRefund {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *s.refunds[id]
}

func (s *fakeRefundStore) sorted() []*omsDomain.SalesOrderRefund {
	out := make([]*omsDomain.SalesOrderRefund, 0, len(s.refunds))
	for _, r := range s.refunds {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

func (s *fakeRefundStore) FindForUpdate(_ context.Context, salesOrderID, refundID string) (*omsDomain.SalesOrderRefund, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.refunds[refundID]
	if !ok || r.SalesOrderID != salesOrderID {
		return nil, omsDomain.ErrSalesOrderRefundNotFound
	}
	c := *r
	return &c, nil
}

func (s *fakeRefundStore) ListBySalesOrder(_ context.Context, salesOrderID string) (omsDomain.SalesOrderRefunds, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out omsDomain.SalesOrderRefunds
	for _, r := range s.sorted() {
		if r.SalesOrderID == salesOrderID {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (s *fakeRefundStore) ClaimNext(_ context.Context, now, until time.Time, token string) (*omsDomain.SalesOrderRefund, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	held := func(orderID, except string) bool {
		for _, o := range s.refunds {
			if o.SalesOrderID == orderID && o.ID != except && o.ClaimedUntil != nil && o.ClaimedUntil.After(now) {
				return true
			}
		}
		return false
	}
	for _, r := range s.sorted() {
		if r.DispatchState != omsDomain.DispatchPending || (r.ClaimedUntil != nil && r.ClaimedUntil.After(now)) ||
			(r.NotBefore != nil && r.NotBefore.After(now)) || held(r.SalesOrderID, r.ID) {
			continue
		}
		r.ClaimToken, r.ClaimedUntil = token, &until
		c := *r
		return &c, nil
	}
	return nil, nil
}

func (s *fakeRefundStore) DueForCheck(_ context.Context, before time.Time, limit int) ([]omsDomain.SalesOrderRefund, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []omsDomain.SalesOrderRefund
	for _, r := range s.sorted() {
		switch r.CheckOutcome {
		case omsDomain.CheckUnclear, omsDomain.CheckUnreachable, omsDomain.CheckTooSoon:
		default:
			continue
		}
		if r.DispatchState == omsDomain.DispatchCheckByHand && r.IsOpen() && r.Attempts > 0 && (r.LastCheckedAt == nil || r.LastCheckedAt.Before(before)) && len(out) < limit {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (s *fakeRefundStore) ClaimRechecks(_ context.Context, now, until time.Time, token string, limit int) ([]omsDomain.SalesOrderRefund, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var due []*omsDomain.SalesOrderRefund
	for _, r := range s.sorted() {
		if r.RecheckPending() && !r.RecheckDueAt.After(now) && !r.InFlight(now) {
			due = append(due, r)
		}
	}
	sort.SliceStable(due, func(i, j int) bool { return due[i].RecheckDueAt.Before(*due[j].RecheckDueAt) })
	var out []omsDomain.SalesOrderRefund
	for _, r := range due {
		if len(out) == limit {
			break
		}
		r.ClaimToken, r.ClaimedUntil = token, &until
		out = append(out, *r)
	}
	return out, nil
}

func (s *fakeRefundStore) SaveDispatch(_ context.Context, r omsDomain.SalesOrderRefund) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.okSaves > 0 {
		s.okSaves--
	} else if s.failSave > 0 {
		s.failSave--
		return errors.New("database down")
	}
	if _, ok := s.refunds[r.ID]; !ok {
		return omsDomain.ErrSalesOrderRefundNotFound
	}
	for _, o := range s.refunds {
		if o.ID != r.ID && r.ChannelRefundReference != "" && o.Route == r.Route && o.ChannelRefundReference == r.ChannelRefundReference {
			return omsDomain.ErrRefundReferenceLinked
		}
	}
	c := r
	s.refunds[r.ID] = &c
	return nil
}

func (s *fakeRefundStore) ReferenceLinked(_ context.Context, route, reference, except string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.refunds {
		if o.ID != except && o.Route == route && o.ChannelRefundReference == reference && reference != "" {
			return true, nil
		}
	}
	return false, nil
}

// fakeDispatchOrders is the orders, with the fields the dispatch writes.
type fakeDispatchOrders struct {
	mu     sync.Mutex
	orders map[string]*omsDomain.SalesOrder
}

func (f *fakeDispatchOrders) FindByID(_ context.Context, id string) (*omsDomain.SalesOrder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.orders[id]
	if !ok {
		return nil, omsDomain.ErrSalesOrderNotFound
	}
	c := *o
	return &c, nil
}

func (f *fakeDispatchOrders) Update(_ context.Context, id string, fields map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.orders[id]
	if v, ok := fields["status"]; ok {
		o.Status = omsDomain.SalesOrderStatus(v.(string))
	}
	if v, ok := fields["needs_manual_refund_review"]; ok {
		o.NeedsManualRefundReview = v.(bool)
	}
	return nil
}

type fakeLineItems struct{}

func (fakeLineItems) FindByID(_ context.Context, id string) (*omsDomain.SalesOrderLineItem, error) {
	sku := "sku-" + id
	return &omsDomain.SalesOrderLineItem{ID: id, SKUID: &sku}, nil
}

// syncOutbox is an outbox safe for two workers at once.
type syncOutbox struct {
	mu       sync.Mutex
	subjects []string
	payloads []map[string]any
}

func (o *syncOutbox) Enqueue(_ context.Context, subject, _ string, payload []byte, _ time.Time) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	var p map[string]any
	_ = json.Unmarshal(payload, &p)
	o.subjects, o.payloads = append(o.subjects, subject), append(o.payloads, p)
	return nil
}
func (o *syncOutbox) FetchPending(_ context.Context, _ int) ([]outbox.Message, error) {
	return nil, nil
}
func (o *syncOutbox) MarkPublished(_ context.Context, _ uint) error { return nil }
func (o *syncOutbox) MarkFailed(_ context.Context, _ uint) error    { return nil }

func (o *syncOutbox) count(subject string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for _, s := range o.subjects {
		if s == subject {
			n++
		}
	}
	return n
}

// channelMode is how the fake channel answers a refund request.
type channelMode int

const (
	channelPays           channelMode = iota
	channelPaysThenTimout             // pays, but the answer is lost
	channelTimesOut                   // the request never arrived
	channelRefuses                    // a clear no
	channelHoldsPending               // accepted, pending at the provider
)

// fakeChannel is a route that keeps its own record of what it paid.
type fakeChannel struct {
	mu        sync.Mutex
	can       bool
	mode      channelMode
	readFails int // ReadRefunds fails this many times
	// lateReads: a refund made shows in reads only after this many reads.
	lateReads int
	refunds   []omsDomain.ChannelRefund
	hiddenFor map[string]int
	calls     int
	keys      []string
	paid      *int64
	// canErr: CanRefund can't tell (its lookup failed).
	canErr error
}

func newFakeChannel() *fakeChannel {
	return &fakeChannel{can: true, hiddenFor: map[string]int{}}
}

func (c *fakeChannel) Key() string { return "stripe" }
func (c *fakeChannel) CanRefund(_ context.Context, _ omsDomain.SalesOrder) (bool, error) {
	return c.can, c.canErr
}

func (c *fakeChannel) ReadRefunds(_ context.Context, _ omsDomain.SalesOrder) (omsDomain.ChannelRefunds, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readFails > 0 {
		c.readFails--
		return omsDomain.ChannelRefunds{}, errors.New("connection refused")
	}
	out := omsDomain.ChannelRefunds{PaidMinorUnits: c.paid, CurrencyCode: "EUR"}
	for _, r := range c.refunds {
		if c.hiddenFor[r.Reference] > 0 {
			c.hiddenFor[r.Reference]--
			continue
		}
		out.Refunds = append(out.Refunds, r)
	}
	return out, nil
}

func (c *fakeChannel) Refund(_ context.Context, _ omsDomain.SalesOrder, r omsDomain.SalesOrderRefund) (omsDomain.ChannelRefund, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	c.keys = append(c.keys, r.IdempotencyKey())
	made := omsDomain.ChannelRefund{Reference: fmt.Sprintf("re_%d", len(c.refunds)+1), OurRefundID: r.ID,
		AmountMinorUnits: r.AmountMinorUnits, CurrencyCode: r.CurrencyCode, Status: omsDomain.ChannelRefundPaid}
	switch c.mode {
	case channelRefuses:
		return omsDomain.ChannelRefund{}, &omsDomain.RefundRefusedError{Reason: "the gateway can't refund this payment"}
	case channelTimesOut:
		return omsDomain.ChannelRefund{}, context.DeadlineExceeded
	case channelHoldsPending:
		made.Status = omsDomain.ChannelRefundPending
	}
	c.refunds = append(c.refunds, made)
	if c.lateReads > 0 {
		c.hiddenFor[made.Reference] = c.lateReads
	}
	if c.mode == channelPaysThenTimout {
		return omsDomain.ChannelRefund{}, errors.New("read tcp: connection reset by peer")
	}
	return made, nil
}

// moneyLeft is what the channel paid back for the refund (or all, "").
func (c *fakeChannel) moneyLeft(refundID string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	var sum int64
	for _, r := range c.refunds {
		if r.Status == omsDomain.ChannelRefundPaid && (refundID == "" || r.OurRefundID == refundID) {
			sum += r.AmountMinorUnits
		}
	}
	return sum
}

// adminRefund is a refund made in the channel's own admin.
func (c *fakeChannel) adminRefund(ref string, amount int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refunds = append(c.refunds, omsDomain.ChannelRefund{Reference: ref, AmountMinorUnits: amount, CurrencyCode: "EUR", Status: omsDomain.ChannelRefundPaid})
}

// moneyLeftFor is what the channel paid back that is linked to r.
func (c *fakeChannel) moneyLeftFor(r omsDomain.SalesOrderRefund) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	var sum int64
	for _, cr := range c.refunds {
		if cr.Status == omsDomain.ChannelRefundPaid && (cr.OurRefundID == r.ID || (r.ChannelRefundReference != "" && cr.Reference == r.ChannelRefundReference)) {
			sum += cr.AmountMinorUnits
		}
	}
	return sum
}
