//go:build integration

package repositories_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/posting"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// paidOrder is a sales order paid at the till (12.10, one cash part) and
// its invoice, issued with the paid text, with the order's payment on it as
// the order rule records it (the order's id kept on the payment), posted.
type paidOrder struct {
	s                    *payoutShop
	invSvc               *appinvoices.Service
	orderID, invoiceID   string
	paymentID            string
	paidText, askingText string
}

func newPaidOrder(t *testing.T) *paidOrder {
	t.Helper()
	s := newPayoutShop(t)
	p := &paidOrder{s: s, invSvc: invoicehandler.NewService(s.db, s.outbox)}
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		raw(`INSERT INTO sales_orders (tenant_id, source, external_order_id, number, warehouse_id, currency_code, status, date_paid,
			total_minor_units, payment_method, occurred_at, created_at, updated_at)
			VALUES (?, 'manual', 'SO-282', 'SO-282', ?, 'EUR', 'processing', '2026-12-10 10:00:00+00', 12100, 'cash', now(), now(), now()) RETURNING id`,
			&p.orderID, s.tid, s.warehouse)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO sales_order_payments (tenant_id, sales_order_id, position, method, amount_minor_units)
			VALUES (?, ?, 0, 'Cash', 12100)`, s.tid, p.orderID).Error)
		raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, issue_date, due_date, sales_order_id)
			VALUES (?, 'issued', '2026-0282', 'EUR', 'en', 'Example Buyer', '2026-12-10', '2026-12-24', ?) RETURNING id`, &p.invoiceID, s.tid, p.orderID)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO invoice_lines (tenant_id, invoice_id, position, description, quantity_milli, unit_price_minor, vat_rate_basis_points)
			VALUES (?, ?, 1, 'Coffee beans', 1000, 12100, 0)`, s.tid, p.invoiceID).Error)
		raw(`INSERT INTO invoice_payments (tenant_id, invoice_id, paid_on, amount_minor, note, ledger_account_id)
			VALUES (?, ?, '2026-12-10', 12100, 'Till Cash, order SO-282', ?) RETURNING id`, &p.paymentID, s.tid, p.invoiceID, s.bankLedger)
		return tx(ctx).Exec(`INSERT INTO external_refs (tenant_id, entity, entity_id, source, external_id) VALUES (?, 'invoice_payment', ?, 'order', ?)`,
			s.tid, p.paymentID, p.orderID).Error
	}))
	texts := dochttp.NewService(s.db, s.outbox, nil, "")
	inv, err := p.invSvc.Get(s.ctx, p.invoiceID)
	require.NoError(t, err)
	p.paidText, err = texts.PaymentText(s.ctx, *inv, true)
	require.NoError(t, err)
	p.askingText, err = texts.PaymentText(s.ctx, *inv, false)
	require.NoError(t, err)
	require.NotEqual(t, p.paidText, p.askingText)
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE invoices SET payment_text = ? WHERE id = ?`, p.paidText, p.invoiceID).Error
	}))

	_, err = s.post.SyncAll(s.ctx, false)
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		e, err := repositories.NewJournalRepo(s.db).LatestBySource(ctx, "invoice_payment", p.paymentID)
		require.NoError(t, err)
		require.NotNil(t, e, "the order's payment is posted")
		assert.Empty(t, e.ReversedByID)
		return nil
	}))
	return p
}

// removal is the shared use case as production wires it, with invoices
// and parts replaced when given (to make a side fail).
func (p *paidOrder) removal(inv interface {
	PaymentsFromOrderInTx(ctx context.Context, salesOrderID string) (*invoices.Invoice, []invoices.Payment, error)
	OrderOfPaymentInTx(ctx context.Context, paymentID string) (string, error)
	DeletePaymentInTx(ctx context.Context, invoiceID, paymentID string) error
}, parts omsDomain.SalesOrderPaymentRepository) *appoms.SalesOrderPaymentRemovalUseCase {
	db := p.s.db
	if inv == nil {
		inv = p.invSvc
	}
	if parts == nil {
		parts = repositories.NewSalesOrderPaymentRepo(db)
	}
	return appoms.NewSalesOrderPaymentRemovalUseCase(appoms.PaymentRemovalDeps{
		DB: db, Orders: repositories.NewSalesOrderRepo(db), Parts: parts,
		Origins:  appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)),
		Invoices: inv, Activities: repositories.NewSalesOrderActivityRepo(db),
		Locks: repositories.NewPeriodsRepo(db), Shop: repositories.NewTenantSettingsRepo(db), Outbox: p.s.outbox,
	})
}

type orderState struct {
	Status   string
	DatePaid *time.Time
	Parts    int64
	Payments int64
	Refs     int64
}

func (p *paidOrder) state(t *testing.T) orderState {
	t.Helper()
	var st orderState
	require.NoError(t, tenant.WithTenant(p.s.ctx, p.s.db, func(ctx context.Context) error {
		require.NoError(t, tx(ctx).Raw(`SELECT status, date_paid FROM sales_orders WHERE id = ?`, p.orderID).Row().Scan(&st.Status, &st.DatePaid))
		require.NoError(t, tx(ctx).Raw(`SELECT COUNT(*) FROM sales_order_payments WHERE sales_order_id = ?`, p.orderID).Scan(&st.Parts).Error)
		require.NoError(t, tx(ctx).Raw(`SELECT COUNT(*) FROM invoice_payments WHERE invoice_id = ?`, p.invoiceID).Scan(&st.Payments).Error)
		return tx(ctx).Raw(`SELECT COUNT(*) FROM external_refs WHERE entity = 'invoice_payment' AND entity_id = ?`, p.paymentID).Scan(&st.Refs).Error
	}))
	return st
}

// assertRemoved: the order waits for its payment, the invoice payment is
// gone with its order ref, its journal entry is reversed with no posting
// problem, and the invoice asks to be paid again.
func (p *paidOrder) assertRemoved(t *testing.T, source string) {
	t.Helper()
	st := p.state(t)
	assert.Equal(t, string(omsDomain.SalesOrderStatusAwaitingPayment), st.Status)
	assert.Nil(t, st.DatePaid)
	assert.Zero(t, st.Parts, "the parts that paid it are gone")
	assert.Zero(t, st.Payments, "the invoice payment is gone")
	assert.Zero(t, st.Refs, "the order's id on it went with it, so settling again records a new payment")

	inv, err := p.invSvc.Get(p.s.ctx, p.invoiceID)
	require.NoError(t, err)
	assert.Equal(t, p.askingText, inv.PaymentText, "the invoice asks to be paid again")

	var removed, deleted int
	for _, e := range p.s.outbox.Events {
		switch e.Subject {
		case events.SalesOrderPaymentRemoved.Subject:
			removed++
			assert.Equal(t, source, e.Data()["source"])
			assert.Equal(t, map[string][2]any{"status": {"processing", "awaiting_payment"}, "payment_parts": {float64(1), float64(0)},
				"date_paid": {e.Changes()["date_paid"][0], nil}}, e.Changes())
		case events.InvoicePaymentDeleted.Subject:
			deleted++
		}
	}
	assert.Equal(t, 1, removed)
	assert.Equal(t, 1, deleted)

	_, err = p.s.post.SyncAll(p.s.ctx, true, posting.InvoicePayment)
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(p.s.ctx, p.s.db, func(ctx context.Context) error {
		e, err := repositories.NewJournalRepo(p.s.db).LatestBySource(ctx, "invoice_payment", p.paymentID)
		require.NoError(t, err)
		require.NotNil(t, e)
		assert.NotEmpty(t, e.ReversedByID, "the payment's journal entry is reversed")
		return nil
	}))
	problems, err := p.s.post.Problems(p.s.ctx)
	require.NoError(t, err)
	assert.Empty(t, problems)

	order, err := p.removal(nil, nil).Check(p.s.ctx, p.orderID)
	require.NoError(t, err)
	assert.ErrorIs(t, order.Refusal, omsDomain.ErrPaymentRemovalNotPaid)
}

func TestOrderPaymentRemoval_Integration_FromTheOrder(t *testing.T) {
	t.Parallel()
	p := newPaidOrder(t)

	check, err := p.removal(nil, nil).Check(p.s.ctx, p.orderID)
	require.NoError(t, err)
	require.NoError(t, check.Refusal)
	assert.Equal(t, []string{p.paymentID}, check.InvoicePaymentIDs)

	got, err := p.removal(nil, nil).RemoveFromOrder(p.s.ctx, p.orderID, omsDomain.SystemUserID)
	require.NoError(t, err)
	assert.Equal(t, omsDomain.SalesOrderStatusAwaitingPayment, got.Status)
	p.assertRemoved(t, appoms.PaymentRemovedOnOrder)

	var activity string
	require.NoError(t, tenant.WithTenant(p.s.ctx, p.s.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT activity_type FROM sales_order_activities WHERE sales_order_id = ?`, p.orderID).Scan(&activity).Error
	}))
	assert.Equal(t, omsDomain.ActivityTypePaymentRemoved, activity, "the audit entry on the order")
}

func TestOrderPaymentRemoval_Integration_FromTheInvoice(t *testing.T) {
	t.Parallel()
	p := newPaidOrder(t)

	require.NoError(t, p.removal(nil, nil).RemoveFromInvoice(p.s.ctx, p.invoiceID, p.paymentID, omsDomain.SystemUserID))

	p.assertRemoved(t, appoms.PaymentRemovedOnInvoice)
}

// failingInvoices deletes the payment, then fails: what the invoice side
// did must not stay.
type failingInvoices struct{ *appinvoices.Service }

func (f failingInvoices) DeletePaymentInTx(ctx context.Context, invoiceID, paymentID string) error {
	if err := f.Service.DeletePaymentInTx(ctx, invoiceID, paymentID); err != nil {
		return err
	}
	return errors.New("invoice side failed")
}

// failingParts fails to delete the order's parts, after the invoice
// payment was deleted in the same transaction.
type failingParts struct {
	*repositories.SalesOrderPaymentRepo
}

func (failingParts) DeleteBySalesOrder(context.Context, string) error {
	return errors.New("order side failed")
}

func TestOrderPaymentRemoval_Integration_EitherSideFailingRollsBackBoth(t *testing.T) {
	t.Parallel()
	p := newPaidOrder(t)
	paid := p.state(t)
	require.Equal(t, orderState{Status: "processing", DatePaid: paid.DatePaid, Parts: 1, Payments: 1, Refs: 1}, paid)

	_, err := p.removal(failingInvoices{p.invSvc}, nil).RemoveFromOrder(p.s.ctx, p.orderID, omsDomain.SystemUserID)
	require.Error(t, err)
	assert.Equal(t, paid, p.state(t), "the invoice payment and the order are as they were")

	err = p.removal(nil, failingParts{repositories.NewSalesOrderPaymentRepo(p.s.db)}).RemoveFromInvoice(p.s.ctx, p.invoiceID, p.paymentID, omsDomain.SystemUserID)
	require.Error(t, err)
	assert.Equal(t, paid, p.state(t), "the order failing keeps the invoice payment")

	inv, err := p.invSvc.Get(p.s.ctx, p.invoiceID)
	require.NoError(t, err)
	assert.Equal(t, p.paidText, inv.PaymentText)
}

// A completed sale whose payment is removed is completed again once paid:
// the removal's time survives the round trip through the order's
// updated_at, and a change made after the removal keeps processing.
func TestOrderPaymentRemoval_Integration_PayingAgainGivesBackTheStatus(t *testing.T) {
	t.Parallel()
	p := newPaidOrder(t)
	require.NoError(t, tenant.WithTenant(p.s.ctx, p.s.db, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE sales_orders SET status = 'completed' WHERE id = ?`, p.orderID).Error
	}))
	_, err := p.removal(nil, nil).RemoveFromOrder(p.s.ctx, p.orderID, omsDomain.SystemUserID)
	require.NoError(t, err)

	whenPaid := func() omsDomain.SalesOrderStatus {
		var got omsDomain.SalesOrderStatus
		require.NoError(t, tenant.WithTenant(p.s.ctx, p.s.db, func(ctx context.Context) error {
			order, err := repositories.NewSalesOrderRepo(p.s.db).FindByID(ctx, p.orderID)
			require.NoError(t, err)
			require.NoError(t, order.CanMarkPaid())
			log, err := repositories.NewSalesOrderActivityRepo(p.s.db).ListBySalesOrder(ctx, p.orderID)
			require.NoError(t, err)
			got = order.StatusWhenPaid(log)
			return nil
		}))
		return got
	}
	assert.Equal(t, omsDomain.SalesOrderStatusCompleted, whenPaid())

	require.NoError(t, tenant.WithTenant(p.s.ctx, p.s.db, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE sales_orders SET updated_at = now() + interval '1 second' WHERE id = ?`, p.orderID).Error
	}))
	assert.Equal(t, omsDomain.SalesOrderStatusProcessing, whenPaid(), "changed after the removal: staff's status stands")
}
