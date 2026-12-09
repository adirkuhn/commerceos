package deliveries

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrPayoutNotFound         = errs.New("DELIVERY_PAYOUT_NOT_FOUND", "payout not found")
	ErrPayoutEmpty            = errs.New("DELIVERY_PAYOUT_EMPTY", "choose at least one delivery to pay")
	ErrPayoutAlreadyPaid      = errs.New("DELIVERY_PAYOUT_ALREADY_PAID", "a chosen delivery was already paid")
	ErrPayoutNeedsKm          = errs.New("DELIVERY_PAYOUT_NEEDS_KM", "a chosen delivery is paid per km and has no distance yet")
	ErrPayoutOrderNotInPeriod = errs.New("DELIVERY_PAYOUT_ORDER_NOT_IN_PERIOD", "a chosen delivery is not the courier's in this period")
	ErrPayoutAlreadyVoided    = errs.New("DELIVERY_PAYOUT_ALREADY_VOIDED", "the payout was already voided")
)

// Totals is an amount excluding VAT, its VAT and the sum, in minor units.
type Totals struct {
	SubtotalMinor int64
	VATMinor      int64
	TotalMinor    int64
}

// TotalsFor adds up amounts (excluding VAT) and puts VAT on the sum,
// rounded half up.
func TotalsFor(amounts []int64, vatRateBasisPoints int) Totals {
	var sub int64
	for _, a := range amounts {
		sub += a
	}
	vat := roundDiv(sub*int64(vatRateBasisPoints), 10_000)
	return Totals{SubtotalMinor: sub, VATMinor: vat, TotalMinor: sub + vat}
}

// StatementLine is one delivery on a courier's statement, priced at the
// courier's current rate.
type StatementLine struct {
	Assignment
	Rate        Rate
	AmountMinor int64
	// NeedsKm: paid per km with no distance yet; AmountMinor is the fixed
	// part only.
	NeedsKm bool
	// PayoutID is the payout that paid the delivery; empty while unpaid.
	PayoutID string
}

// Statement is what a courier delivered in a period and what is still
// owed for it.
type Statement struct {
	Courier  *Courier
	From, To time.Time
	Lines    []StatementLine
	// Unpaid totals the deliveries not paid yet.
	Unpaid Totals
	// NeedsKm counts unpaid deliveries still missing their km.
	NeedsKm int
}

// NewStatement prices the courier's assignments in the period. paidBy maps
// a paid order to its payout.
func NewStatement(c *Courier, from, to time.Time, assignments []Assignment, paidBy map[string]string) Statement {
	s := Statement{Courier: c, From: from, To: to, Lines: make([]StatementLine, 0, len(assignments))}
	var unpaid []int64
	for _, a := range assignments {
		rate := c.RateFor(a.ShippingMethod)
		amount, needsKm := rate.Amount(a.DistanceMeters)
		line := StatementLine{Assignment: a, Rate: rate, AmountMinor: amount, NeedsKm: needsKm, PayoutID: paidBy[a.SalesOrderID]}
		if line.PayoutID == "" {
			unpaid = append(unpaid, amount)
			if needsKm {
				s.NeedsKm++
			}
		}
		s.Lines = append(s.Lines, line)
	}
	slices.SortStableFunc(s.Lines, func(a, b StatementLine) int {
		return cmp.Or(a.DeliveryDate.Compare(b.DeliveryDate), cmp.Compare(a.OrderNumber, b.OrderNumber))
	})
	s.Unpaid = TotalsFor(unpaid, c.VATRateBasisPoints)
	return s
}

// PayoutStatus: a payout is paid when made; voiding frees its deliveries
// to be paid again.
type PayoutStatus string

const (
	PayoutPaid   PayoutStatus = "paid"
	PayoutVoided PayoutStatus = "voided"
)

// PayoutLine is one paid delivery, its amount frozen at payment.
type PayoutLine struct {
	SalesOrderID   string
	OrderNumber    string
	ShippingMethod string
	DeliveryDate   time.Time
	DistanceMeters *int
	Rate           Rate
	AmountMinor    int64
}

// Payout records that a courier was paid for a set of deliveries, so none
// of them is paid twice. The courier's own invoice for the period is
// referenced, and booked in bookkeeping like any purchase invoice.
type Payout struct {
	ID                 string
	TenantID           string
	CourierID          string
	CourierName        string
	CurrencyCode       string
	PeriodFrom         time.Time
	PeriodTo           time.Time
	VATRateBasisPoints int
	Totals             Totals
	InvoiceReference   string
	Note               string
	Status             PayoutStatus
	PaidAt             time.Time
	VoidedAt           *time.Time
	Lines              []PayoutLine
}

// NewPayout pays the chosen orders of the statement: each must be on it,
// unpaid and fully priced (its km known when paid per km).
func NewPayout(s Statement, salesOrderIDs []string, invoiceReference, note string, now time.Time) (*Payout, error) {
	byOrder := make(map[string]StatementLine, len(s.Lines))
	for _, l := range s.Lines {
		byOrder[l.SalesOrderID] = l
	}
	var lines []PayoutLine
	var amounts []int64
	seen := map[string]bool{}
	for _, id := range salesOrderIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		l, ok := byOrder[id]
		switch {
		case !ok:
			return nil, ErrPayoutOrderNotInPeriod
		case l.PayoutID != "":
			return nil, ErrPayoutAlreadyPaid
		case l.NeedsKm:
			return nil, ErrPayoutNeedsKm
		}
		lines = append(lines, PayoutLine{
			SalesOrderID: l.SalesOrderID, OrderNumber: l.OrderNumber, ShippingMethod: l.ShippingMethod,
			DeliveryDate: l.DeliveryDate, DistanceMeters: l.DistanceMeters, Rate: l.Rate, AmountMinor: l.AmountMinor,
		})
		amounts = append(amounts, l.AmountMinor)
	}
	if len(lines) == 0 {
		return nil, ErrPayoutEmpty
	}
	c := s.Courier
	return &Payout{
		TenantID: c.TenantID, CourierID: c.ID, CourierName: c.Name, CurrencyCode: c.CurrencyCode,
		PeriodFrom: s.From, PeriodTo: s.To, VATRateBasisPoints: c.VATRateBasisPoints,
		Totals:           TotalsFor(amounts, c.VATRateBasisPoints),
		InvoiceReference: strings.TrimSpace(invoiceReference), Note: strings.TrimSpace(note),
		Status: PayoutPaid, PaidAt: now, Lines: lines,
	}, nil
}

// Void undoes the payout: its deliveries can be paid again.
func (p *Payout) Void(now time.Time) error {
	if p.Status == PayoutVoided {
		return ErrPayoutAlreadyVoided
	}
	p.Status = PayoutVoided
	p.VoidedAt = &now
	return nil
}

// PayoutRepository persists payouts. Create returns ErrPayoutAlreadyPaid
// when one of its orders is on another payout that isn't voided.
type PayoutRepository interface {
	Create(ctx context.Context, p *Payout) error
	Get(ctx context.Context, id string) (*Payout, error)
	List(ctx context.Context, courierID string) ([]Payout, error)
	Void(ctx context.Context, p *Payout) error
	// PaidBy maps each given order that is on a payout not voided to it.
	PaidBy(ctx context.Context, salesOrderIDs []string) (map[string]string, error)
}
