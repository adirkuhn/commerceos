package invoices_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// memLinks is the order lookups over memInvoices; keys are each order's
// number and id where it came from.
type memLinks struct {
	m    *memInvoices
	keys map[string][2]string
}

func (l memLinks) OrderKeys(_ context.Context, id string) (string, string, error) {
	k := l.keys[id]
	return k[0], k[1], nil
}
func (l memLinks) UnlinkedExternalByReference(_ context.Context, refs []string, limit int) ([]invoices.Invoice, error) {
	var out []invoices.Invoice
	for _, inv := range l.m.byID {
		for _, r := range refs {
			if inv.External && inv.SalesOrderID == nil && inv.Reference == r && len(out) < limit {
				out = append(out, inv)
			}
		}
	}
	return out, nil
}
func (l memLinks) LinkOrder(_ context.Context, invoiceID, orderID string) (bool, error) {
	inv := l.m.byID[invoiceID]
	if inv.SalesOrderID != nil {
		return false, nil
	}
	inv.SalesOrderID = &orderID
	l.m.byID[invoiceID] = inv
	return true, nil
}
func (l memLinks) OrdersByKeys(_ context.Context, keys []string) ([]invoices.OrderKeyMatch, error) {
	var out []invoices.OrderKeyMatch
	for id, k := range l.keys {
		for _, key := range keys {
			if key != "" && (k[0] == key || k[1] == key) {
				m := invoices.OrderKeyMatch{Key: key, OrderID: id}
				for _, inv := range l.m.byID {
					if inv.SalesOrderID != nil && *inv.SalesOrderID == id {
						m.InvoiceID = inv.ID
					}
				}
				out = append(out, m)
			}
		}
	}
	return out, nil
}

func linkedDeps() (deps, memLinks) {
	d := orderDeps()
	return d, memLinks{m: d.repo, keys: map[string][2]string{"order-1": {"CO-1042", "POS-1700000000001"}}}
}

func (d deps) linked(t *testing.T, l memLinks) *appinvoices.Service {
	return d.service(t).WithOrderLinks(l)
}

// recorded records an external invoice with reference ref, as an import
// would.
func recorded(t *testing.T, d deps, l memLinks, number, ref string) *invoices.Invoice {
	t.Helper()
	in := externalInput()
	in.Number, in.Draft.Reference = number, ref
	inv, err := d.linked(t, l).RecordExternal(shopCtx(), in, nil)
	require.NoError(t, err)
	return inv
}

func TestFromOrder_an_order_whose_sale_was_recorded_is_not_invoiced_again(t *testing.T) {
	for name, ref := range map[string]string{"by number": "CO-1042", "as a webshop names it": "Order #CO-1042", "by the till's id": "POS-1700000000001"} {
		t.Run(name, func(t *testing.T) {
			d, l := linkedDeps()
			sale := recorded(t, d, l, "EXT-1", ref)

			_, err := d.linked(t, l).FromOrder(shopCtx(), "order-1")

			assert.ErrorIs(t, err, invoices.ErrOrderAlreadyInvoiced)
			assert.Len(t, d.repo.byID, 1, "no second invoice")
			require.NotNil(t, d.repo.byID[sale.ID].SalesOrderID)
			assert.Equal(t, "order-1", *d.repo.byID[sale.ID].SalesOrderID, "the recorded sale is now the order's invoice")
			assert.Contains(t, d.outbox.Subjects(), "invoices.external_invoice.order_linked")
		})
	}
}

func TestFindBySalesOrder_links_the_recorded_sale(t *testing.T) {
	d, l := linkedDeps()
	sale := recorded(t, d, l, "EXT-1", "CO-1042")

	got, err := d.linked(t, l).FindBySalesOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, sale.ID, got.ID)
	assert.Equal(t, "order-1", *got.SalesOrderID)
}

func TestFromOrder_two_recorded_sales_that_fit_link_neither(t *testing.T) {
	d, l := linkedDeps()
	recorded(t, d, l, "EXT-1", "CO-1042")
	recorded(t, d, l, "EXT-2", "CO-1042")

	inv, err := d.linked(t, l).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err, "which one is the order's is the shop's to say")
	assert.False(t, inv.External)
	assert.NotContains(t, d.outbox.Subjects(), "invoices.external_invoice.order_linked")
}

func TestFromOrder_a_refund_or_another_reference_is_no_match(t *testing.T) {
	d, l := linkedDeps()
	recorded(t, d, l, "EXT-1", "Refund order #CO-1042")
	recorded(t, d, l, "EXT-2", "CO-10420")

	inv, err := d.linked(t, l).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "order-1", *inv.SalesOrderID)
	assert.False(t, inv.External)
}

func TestOrdersByKeys_tells_several_orders_apart(t *testing.T) {
	d, l := linkedDeps()
	l.keys["order-2"] = [2]string{"77", ""}
	l.keys["order-3"] = [2]string{"77", ""}
	sale := recorded(t, d, l, "EXT-1", "CO-1042")
	_, err := d.linked(t, l).FindBySalesOrder(shopCtx(), "order-1")
	require.NoError(t, err)

	got, err := d.linked(t, l).OrdersByKeys(shopCtx(), []string{"CO-1042", "77", "none"})

	require.NoError(t, err)
	assert.Equal(t, appinvoices.OrderInvoice{OrderID: "order-1", InvoiceID: sale.ID}, got["CO-1042"])
	assert.True(t, got["77"].Several)
	assert.NotContains(t, got, "none")
}

func TestUpdateExternal_keeps_the_order_it_invoices(t *testing.T) {
	d, l := linkedDeps()
	sale := recorded(t, d, l, "EXT-1", "CO-1042")
	_, err := d.linked(t, l).FindBySalesOrder(shopCtx(), "order-1")
	require.NoError(t, err)

	in := externalInput()
	in.Number = "EXT-1b"
	got, err := d.linked(t, l).UpdateExternal(shopCtx(), sale.ID, in, nil, false)

	require.NoError(t, err)
	require.NotNil(t, got.SalesOrderID, "a change by hand keeps the order")
	assert.Equal(t, "order-1", *got.SalesOrderID)
}

// numbered records an external invoice numbered as the order, with no
// reference naming it (an import of books that number their sales by
// the order), and gives the order that invoice's total.
func numbered(t *testing.T, d *deps, l memLinks, number string) *invoices.Invoice {
	t.Helper()
	in := externalInput()
	in.Number, in.Draft.Reference = number, ""
	inv, err := d.linked(t, l).RecordExternal(shopCtx(), in, nil)
	require.NoError(t, err)
	o := d.orders
	o.order.TotalMinorUnits = inv.Totals().Gross
	d.orders = o
	return inv
}

func TestFromOrder_a_recorded_sale_numbered_as_the_order_with_its_total_is_the_orders(t *testing.T) {
	d, l := linkedDeps()
	sale := numbered(t, &d, l, "CO-1042")
	svc, _ := dedupeService(t, d)

	_, err := svc.WithOrderLinks(l).FromOrder(shopCtx(), "order-1")

	assert.ErrorIs(t, err, invoices.ErrOrderAlreadyInvoiced)
	assert.Len(t, d.repo.byID, 1, "no second invoice")
	require.NotNil(t, d.repo.byID[sale.ID].SalesOrderID)
	assert.Equal(t, "order-1", *d.repo.byID[sale.ID].SalesOrderID, "linked to the order")
	assert.Contains(t, d.outbox.Subjects(), "invoices.external_invoice.order_linked")
}

func TestFromOrder_a_recorded_sale_numbered_as_the_order_with_another_total_is_not(t *testing.T) {
	d, l := linkedDeps()
	numbered(t, &d, l, "CO-1042")
	o := d.orders
	o.order.TotalMinorUnits++
	d.orders = o
	svc, _ := dedupeService(t, d)

	inv, err := svc.WithOrderLinks(l).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err, "a total that differs is the shop's to judge")
	assert.False(t, inv.External)
	assert.Len(t, d.repo.byID, 2)
}
