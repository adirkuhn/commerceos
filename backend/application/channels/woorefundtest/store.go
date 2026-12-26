// Package woorefundtest is a fake WooCommerce shop for refund tests: it
// keeps its own record of every refund it made and of the money that left
// it, so a test checks what the shop paid, not only what CommerceOS saved.
package woorefundtest

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// Mode is how the shop answers a refund request.
type Mode int

const (
	// Pays: the gateway pays and the shop answers.
	Pays Mode = iota
	// Refuses: the gateway refuses; nothing is made.
	Refuses
	// TimesOutUnhandled: the request never reached the shop.
	TimesOutUnhandled
	// PaysThenTimesOut: the gateway paid, the answer was lost.
	PaysThenTimesOut
	// RecordsOnly: the shop records the refund without paying (WooCommerce's
	// "manual" refund).
	RecordsOnly
)

// ErrTimeout is the fake's lost answer.
var ErrTimeout = errors.New("woorefundtest: context deadline exceeded")

// Store is one fake shop. The zero Mode pays. Unused WooClient methods
// panic (the embedded interface is nil).
type Store struct {
	integrationsDomain.WooClient

	mu    sync.Mutex
	Mode  Mode
	Order integrationsDomain.WooOrder
	// ReadFails: this many reads (order or refunds) fail first.
	ReadFails int
	// OrderReadFails: this many order reads fail first (refunds still read).
	OrderReadFails int
	refunds        []integrationsDomain.WooRefund
	created        []integrationsDomain.WooRefundInput
	nextID         int
}

// NewStore is a shop with order wo.
func NewStore(wo integrationsDomain.WooOrder) *Store { return &Store{Order: wo, nextID: 900} }

func (s *Store) GetOrder(_ context.Context, externalOrderID string) (*integrationsDomain.WooOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.readFails(); err != nil {
		return nil, err
	}
	if s.OrderReadFails > 0 {
		s.OrderReadFails--
		return nil, errors.New("woorefundtest: order not read")
	}
	if externalOrderID != strconv.Itoa(s.Order.ID) {
		return nil, errors.New("woorefundtest: no such order " + externalOrderID)
	}
	o := s.Order
	return &o, nil
}

func (s *Store) ListOrderRefunds(_ context.Context, externalOrderID string) ([]integrationsDomain.WooRefund, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.readFails(); err != nil {
		return nil, err
	}
	if externalOrderID != strconv.Itoa(s.Order.ID) {
		return nil, errors.New("woorefundtest: no such order " + externalOrderID)
	}
	return append([]integrationsDomain.WooRefund(nil), s.refunds...), nil
}

func (s *Store) readFails() error {
	if s.ReadFails > 0 {
		s.ReadFails--
		return errors.New("woorefundtest: connection refused")
	}
	return nil
}

func (s *Store) CreateOrderRefund(_ context.Context, externalOrderID string, in integrationsDomain.WooRefundInput) (integrationsDomain.WooRefund, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.created = append(s.created, in)
	switch {
	case externalOrderID != strconv.Itoa(s.Order.ID):
		return integrationsDomain.WooRefund{}, &integrationsDomain.PaymentRefundRefusedError{Reason: "Invalid ID."}
	case s.Mode == Refuses:
		return integrationsDomain.WooRefund{}, &integrationsDomain.PaymentRefundRefusedError{Reason: "Refund failed: the charge was disputed"}
	case s.Mode == TimesOutUnhandled:
		return integrationsDomain.WooRefund{}, ErrTimeout
	}
	s.nextID++
	made := integrationsDomain.WooRefund{ID: strconv.Itoa(s.nextID), Amount: in.Amount, Reason: in.Reason,
		OurRefundID: in.OurRefundID, RefundedPayment: s.Mode != RecordsOnly && in.PayThroughGateway}
	s.refunds = append(s.refunds, made)
	if s.Mode == PaysThenTimesOut {
		return integrationsDomain.WooRefund{}, ErrTimeout
	}
	return made, nil
}

// AdminRefund is a refund made in WooCommerce's admin: no CommerceOS id.
// paid false is a "manual" refund (recorded, nothing paid).
func (s *Store) AdminRefund(amount string, paid bool) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	id := strconv.Itoa(s.nextID)
	s.refunds = append(s.refunds, integrationsDomain.WooRefund{ID: id, Amount: amount, RefundedPayment: paid})
	return id
}

// Delete removes refund id from the shop, as the Revolut plugin does when
// the gateway refuses a refund after WooCommerce made it: the money it
// paid is no more (it never left).
func (s *Store) Delete(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.refunds[:0]
	for _, r := range s.refunds {
		if r.ID != id {
			kept = append(kept, r)
		}
	}
	s.refunds = kept
}

// Created is every refund request the shop got, in order.
func (s *Store) Created() []integrationsDomain.WooRefundInput {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]integrationsDomain.WooRefundInput(nil), s.created...)
}

// Refunds is every refund the shop has.
func (s *Store) Refunds() []integrationsDomain.WooRefund {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]integrationsDomain.WooRefund(nil), s.refunds...)
}

// MoneyLeft is what the gateway paid back, in minor units: for the
// refunds carrying ourRefundID, or all when it is "".
func (s *Store) MoneyLeft(ourRefundID string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var sum int64
	for _, r := range s.refunds {
		if r.RefundedPayment && (ourRefundID == "" || r.OurRefundID == ourRefundID) {
			sum += minor(r.Amount)
		}
	}
	return sum
}

// minor reads a two-decimal amount ("5.45") the fake made itself.
func minor(amount string) int64 {
	whole, frac, _ := strings.Cut(strings.TrimPrefix(amount, "-"), ".")
	frac = (frac + "00")[:2]
	w, err1 := strconv.ParseInt(whole, 10, 64)
	f, err2 := strconv.ParseInt(frac, 10, 64)
	if err1 != nil || err2 != nil {
		panic("woorefundtest: amount " + amount)
	}
	return w*100 + f
}

// Clients hands out the store for its one connection.
type Clients struct {
	ConnectionID string
	Store        *Store
	Err          error
}

func (c *Clients) ClientFor(_ context.Context, connectionID string) (integrationsDomain.WooClient, error) {
	if c.Err != nil {
		return nil, c.Err
	}
	if connectionID != c.ConnectionID {
		return nil, integrationsDomain.ErrConnectionNotFound
	}
	return c.Store, nil
}

// Origins answers where orders came from.
type Origins struct {
	mu      sync.Mutex
	ByID    map[string]integrationsDomain.SalesOrderOrigin
	Err     error
	Lookups int
}

// WooOrigin is order salesOrderID imported from Woo order externalOrderID
// through connectionID.
func WooOrigin(salesOrderID, connectionID, externalOrderID string) *Origins {
	return &Origins{ByID: map[string]integrationsDomain.SalesOrderOrigin{salesOrderID: {
		SalesOrderID: salesOrderID, Origin: integrationsDomain.OriginWooCommerce, ConnectionID: &connectionID, ExternalOrderID: externalOrderID,
	}}}
}

func (o *Origins) Of(_ context.Context, salesOrderID string) (*integrationsDomain.SalesOrderOrigin, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.Lookups++
	if o.Err != nil {
		return nil, o.Err
	}
	origin, ok := o.ByID[salesOrderID]
	if !ok {
		return nil, integrationsDomain.ErrSalesOrderOriginNotFound
	}
	return &origin, nil
}

// Methods is the shop's setting per payment method (WooRefundRoute's
// read); a method not in it is not saved (by hand). Err fails every read.
type Methods struct {
	mu   sync.Mutex
	ByPM map[string]omsDomain.WooRefundMethod
	Err  error
}

// AllThroughGateway sets paymentMethods to be refunded through the gateway.
func AllThroughGateway(paymentMethods ...string) *Methods {
	m := &Methods{ByPM: map[string]omsDomain.WooRefundMethod{}}
	for _, pm := range paymentMethods {
		m.Set(omsDomain.WooRefundMethod{PaymentMethod: pm, Mode: omsDomain.WooRefundThroughGateway})
	}
	return m
}

// Set saves one method's setting.
func (m *Methods) Set(method omsDomain.WooRefundMethod) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ByPM == nil {
		m.ByPM = map[string]omsDomain.WooRefundMethod{}
	}
	method.PaymentMethod = omsDomain.WooRefundMethodKey(method.PaymentMethod)
	m.ByPM[method.PaymentMethod] = method
}

func (m *Methods) Get(_ context.Context, paymentMethod string) (*omsDomain.WooRefundMethod, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return nil, m.Err
	}
	got, ok := m.ByPM[omsDomain.WooRefundMethodKey(paymentMethod)]
	if !ok {
		return nil, nil
	}
	return &got, nil
}
