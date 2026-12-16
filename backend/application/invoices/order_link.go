package invoices

import (
	"context"
	"errors"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// orderLinks finds what links an order and an invoice recorded from
// elsewhere (infrastructure/repositories.InvoiceRepo).
type orderLinks interface {
	// OrderKeys are the order's number and its id where it came from.
	OrderKeys(ctx context.Context, salesOrderID string) (number, externalID string, err error)
	// UnlinkedExternalByReference lists up to limit external invoices with
	// no order whose reference is one of refs.
	UnlinkedExternalByReference(ctx context.Context, refs []string, limit int) ([]invoices.Invoice, error)
	// LinkOrder makes the external invoice the order's, unless it is some
	// order's already; false when it was.
	LinkOrder(ctx context.Context, invoiceID, salesOrderID string) (bool, error)
	// OrdersByKeys finds the orders whose number or id where they came from
	// is one of keys, with the invoice each has.
	OrdersByKeys(ctx context.Context, keys []string) ([]invoices.OrderKeyMatch, error)
}

// WithOrderLinks lets the service find an order's invoice recorded from
// elsewhere (an import, a till) by its reference.
func (s *Service) WithOrderLinks(l orderLinks) *Service {
	s.links = l
	return s
}

// invoiceOfOrder is the order's invoice: the one made from it, else the
// one recorded from elsewhere whose reference names it, which is then
// linked to it. Every way an order is invoiced asks this first, so an
// order that came in after its sale was recorded is never invoiced twice.
// ErrNotFound when it has none. Runs in the caller's tenant transaction.
func (s *Service) invoiceOfOrder(ctx context.Context, salesOrderID string) (*invoices.Invoice, error) {
	inv, err := s.repo.FindBySalesOrder(ctx, salesOrderID)
	if err == nil || !errors.Is(err, invoices.ErrNotFound) || s.links == nil {
		return inv, err
	}
	number, externalID, err := s.links.OrderKeys(ctx, salesOrderID)
	if err != nil {
		return nil, err
	}
	refs := invoices.OrderReferences(number, externalID)
	if len(refs) == 0 {
		return nil, invoices.ErrNotFound
	}
	found, err := s.links.UnlinkedExternalByReference(ctx, refs, 2)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		if found, err = s.numberedAsOrder(ctx, salesOrderID); err != nil {
			return nil, err
		}
	}
	if len(found) != 1 {
		// None, or several that fit: which is the order's is the shop's
		// to say.
		return nil, invoices.ErrNotFound
	}
	linked, err := s.links.LinkOrder(ctx, found[0].ID, salesOrderID)
	if err != nil {
		return nil, err
	}
	if !linked {
		return nil, invoices.ErrNotFound
	}
	out := found[0]
	out.SalesOrderID = &salesOrderID
	if err := eventrecord.Record(ctx, s.outbox, events.InvoiceExternalOrderLinked, out.ID, eventrecord.Data{"sales_order_id": salesOrderID}); err != nil {
		return nil, err
	}
	return &out, nil
}

// numberedAsOrder is the external invoice with no order numbered as the
// order is, with the order's total in its currency (the invoices finder,
// source order): books that number their sales by the order recorded it
// without naming the order in its reference. None without the finder.
func (s *Service) numberedAsOrder(ctx context.Context, salesOrderID string) ([]invoices.Invoice, error) {
	if s.dedupe == nil || s.orders == nil {
		return nil, nil
	}
	order, err := s.orders.FindByID(ctx, salesOrderID)
	if err != nil {
		return nil, err
	}
	matches, err := Finder{Store: s.dedupe.Store}.FindExisting(ctx, []invoices.Candidate{{Number: order.Number,
		Currency: order.CurrencyCode, Gross: order.TotalMinorUnits, HasTotal: order.TotalMinorUnits != 0,
		Source: invoices.SourceOrder, ExternalID: order.ID}})
	if err != nil || len(matches) != 1 {
		return nil, err
	}
	inv, err := s.repo.Get(ctx, matches[0].ID)
	if err != nil {
		return nil, err
	}
	if !inv.External || inv.SalesOrderID != nil {
		return nil, nil
	}
	return []invoices.Invoice{*inv}, nil
}

// OrderInvoice is an order found by a key, with its invoice ("" for none).
type OrderInvoice struct {
	OrderID   string
	InvoiceID string
	// Several is true when more than one order has the key: which one is
	// meant is the shop's to say.
	Several bool
}

// OrdersByKeys finds, for each key (an order's number or its id where it
// came from), the order it names and the invoice that order has.
func (s *Service) OrdersByKeys(ctx context.Context, keys []string) (map[string]OrderInvoice, error) {
	out := map[string]OrderInvoice{}
	if len(keys) == 0 || s.links == nil {
		return out, nil
	}
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		ms, err := s.links.OrdersByKeys(ctx, keys)
		if err != nil {
			return err
		}
		for _, m := range ms {
			have, ok := out[m.Key]
			switch {
			case !ok:
				out[m.Key] = OrderInvoice{OrderID: m.OrderID, InvoiceID: m.InvoiceID}
			case have.OrderID != m.OrderID:
				have.Several = true
				out[m.Key] = have
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("findOrdersByKey: %w", err)
	}
	return out, nil
}
