//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/application/orderrules"
	"github.com/adirkuhn/commerceos/domain/banking"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/invoices"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/workflows"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A paid sale at the till -- no customer, lines including VAT, paid by
// Revolut -- under a rule that issues and settles: it becomes an issued,
// paid invoice whose total is the till's, its payment booked on the
// Revolut account rather than waiting on suspense (issue #35).
func TestOrderRule_Integration_APaidTillSaleIsIssuedAndSettled(t *testing.T) {
	t.Parallel()
	sale := tillSaleUnderRule(t, "sales_low", true)
	ctx, svc, orderID, ledger, now := sale.ctx, sale.svc, sale.orderID, sale.ledger, sale.now

	require.NoError(t, sale.applier.Apply(ctx, orderID))
	assert.Equal(t, omsDomain.ActivityTypeInvoiceByRule, sale.activity(t).ActivityType)

	inv, err := svc.FindBySalesOrder(ctx, orderID)
	require.NoError(t, err)
	inv, err = svc.Get(ctx, inv.ID)
	require.NoError(t, err)
	assert.Equal(t, invoices.Issued, inv.Status, "issued, not left a draft")
	assert.NotEmpty(t, inv.Number)
	assert.Equal(t, "Kassaverkoop", inv.BillTo.Name)
	assert.True(t, inv.PricesIncludeTax)
	totals := inv.Totals()
	assert.Equal(t, int64(798), totals.Gross, "the till's total, not a cent off")
	require.Len(t, totals.ByRate, 1)
	assert.Equal(t, 900, totals.ByRate[0].RateBasisPoints)
	assert.Equal(t, int64(38+21+8), totals.ByRate[0].VAT, "the VAT the till charged on its lines, copied (9% of 7.98 worked out again would be 0.66)")

	require.Len(t, inv.Payments, 1)
	p := inv.Payments[0]
	assert.Equal(t, int64(798), p.AmountMinor)
	require.NotNil(t, p.LedgerAccountID)
	assert.Equal(t, ledger, *p.LedgerAccountID, "booked on the Revolut account")
	assert.False(t, p.Waiting(), "nothing waits on suspense")
	assert.Equal(t, int64(0), inv.Settlement(now).Balance, "paid in full")
}

// A till sale with a priced line at 0% VAT: the rule that issues keeps
// the invoice as a draft, records no payment and says why (issue #68).
func TestOrderRule_Integration_ATillSaleWithA0PercentLineStaysADraft(t *testing.T) {
	t.Parallel()
	sale := tillSaleUnderRule(t, "sales_zero", true)
	ctx, svc, orderID := sale.ctx, sale.svc, sale.orderID

	require.NoError(t, sale.applier.Apply(ctx, orderID))
	a := sale.activity(t)
	assert.Equal(t, omsDomain.ActivityTypeInvoiceRuleHeld, a.ActivityType, a.Summary)

	inv, err := svc.FindBySalesOrder(ctx, orderID)
	require.NoError(t, err)
	inv, err = svc.Get(ctx, inv.ID)
	require.NoError(t, err)
	assert.Equal(t, invoices.Draft, inv.Status)
	assert.Empty(t, inv.Number)
	assert.Empty(t, inv.Payments)

	// Applied again (the event delivered twice): still one invoice.
	require.NoError(t, sale.applier.Apply(ctx, orderID))
	again, err := svc.FindBySalesOrder(ctx, orderID)
	require.NoError(t, err)
	assert.Equal(t, inv.ID, again.ID)
}

// A 0% line at a code zero-rated on purpose (an export) is meant to carry
// no VAT: the rule issues the invoice (issue #122).
func TestOrderRule_Integration_ATillSaleZeroRatedOnPurposeIsIssued(t *testing.T) {
	t.Parallel()
	sale := tillSaleUnderRule(t, "sales_export", true)

	require.NoError(t, sale.applier.Apply(sale.ctx, sale.orderID))
	assert.Equal(t, omsDomain.ActivityTypeInvoiceByRule, sale.activity(t).ActivityType)
	inv, err := sale.svc.FindBySalesOrder(sale.ctx, sale.orderID)
	require.NoError(t, err)
	assert.Equal(t, invoices.Issued, inv.Status)
}

// A rule told not to hold 0% lines issues the invoice whatever its VAT
// (issue #122).
func TestOrderRule_Integration_ARuleNotHoldingZeroVATIssues(t *testing.T) {
	t.Parallel()
	sale := tillSaleUnderRule(t, "sales_zero", false)

	require.NoError(t, sale.applier.Apply(sale.ctx, sale.orderID))
	assert.Equal(t, omsDomain.ActivityTypeInvoiceByRule, sale.activity(t).ActivityType)
	inv, err := sale.svc.FindBySalesOrder(sale.ctx, sale.orderID)
	require.NoError(t, err)
	assert.Equal(t, invoices.Issued, inv.Status)
}

type tillSale struct {
	ctx             context.Context
	db              *gorm.DB
	svc             *appinvoices.Service
	applier         *orderrules.Applier
	orderID, ledger string
	now             time.Time
}

// activity is the one activity the order has.
func (s tillSale) activity(t *testing.T) struct{ ActivityType, Summary string } {
	t.Helper()
	var rows []struct{ ActivityType, Summary string }
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT activity_type, summary || metadata::text AS summary FROM sales_order_activities WHERE sales_order_id = ?`, s.orderID).Scan(&rows).Error
	}))
	require.Len(t, rows, 1)
	return rows[0]
}

// tillSaleUnderRule is a paid till sale of three lines including VAT, the
// third (an open item of 1.00) coded openItemCode, under a rule that
// issues and settles Revolut sales, keeping it a draft for an unexpected
// 0% line when holdZeroVAT.
func tillSaleUnderRule(t *testing.T, openItemCode string, holdZeroVAT bool) tillSale {
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	rules, outbox := repositories.NewOrderRuleRepo(db), repositories.NewOutboxRepository(db)
	orders, lines := repositories.NewSalesOrderRepo(db), repositories.NewSalesOrderLineItemRepo(db)
	origins := repositories.NewSalesOrderOriginRepo(db)
	now := time.Now().UTC()

	var orderID, ledger string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, repositories.NewTenantSettingsRepo(db).Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tid,
			DefaultCurrency: "EUR", Language: "nl", DefaultTaxCountry: "NL"}))
		codes := vat.SeedFor("NL", "nl")
		for i := range codes {
			codes[i].TenantID = tid
		}
		require.NoError(t, repositories.NewVATCodeRepo(db).CreateAll(ctx, codes))
		codeOf := map[string]string{}
		for _, c := range codes {
			codeOf[c.Key] = c.ID
		}

		wf, err := workflows.New(tid, workflows.Input{Name: "Till", PaymentTermDays: 0}, now)
		require.NoError(t, err)
		require.NoError(t, repositories.NewWorkflowRepo(db).Create(ctx, wf))
		rule, err := workflows.NewOrderRule(tid, wf.ID, workflows.RuleInput{Name: "POS", Enabled: true, Sources: []string{"pos"},
			PaymentMethods: []string{"Revolut"}, TriggerStatus: "completed", Action: "issue", Settle: true, HoldZeroVAT: holdZeroVAT}, now)
		require.NoError(t, err)
		require.NoError(t, rules.CreateRule(ctx, rule))

		revolut := bankAccount(t, ctx, repositories.NewBankingRepo(db), tid, banking.AccountInput{Name: "Revolut merchant",
			Kind: banking.KindPaymentProvider, Provider: banking.ProviderRevolut, Currency: "EUR", Active: true})
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '1120', 'Revolut', 'liquid_assets') RETURNING id`, tid).Scan(&ledger).Error)
		require.NoError(t, tx(ctx).Exec(`UPDATE financial_accounts SET ledger_account_id = ? WHERE id = ?`, ledger, revolut.ID).Error)
		settings, err := workflows.NewRuleSettings("Kassaverkoop")
		require.NoError(t, err)
		require.NoError(t, rules.SaveRuleSettings(ctx, settings))
		require.NoError(t, repositories.NewPaymentMethodRepo(db).Save(ctx, []paymentmethods.Method{{Channel: "pos", Code: "revolut", AccountID: &revolut.ID}}))

		order := omsDomain.SalesOrder{TenantID: tid, Number: "POS-1", WarehouseID: warehouseID, CurrencyCode: "EUR",
			Status: omsDomain.SalesOrderStatusCompleted, PaymentMethod: "Revolut", TaxTotalMinorUnits: 59 + taxIn(openItemCode), TotalMinorUnits: 798,
			DatePaid: &now, OccurredAt: now, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, orders.Create(ctx, &order))
		orderID = order.ID
		for _, li := range []omsDomain.SalesOrderLineItem{
			{Name: "Croissant", Quantity: 1, PriceMinorUnits: 449, TotalMinorUnits: 449, TotalTaxMinorUnits: 38, VATCodeID: codeRef(codeOf, "sales_low")},
			{Name: "Coffee", Quantity: 1, PriceMinorUnits: 249, TotalMinorUnits: 249, TotalTaxMinorUnits: 21, VATCodeID: codeRef(codeOf, "sales_low")},
			{Name: "Open item", Quantity: 1, PriceMinorUnits: 100, TotalMinorUnits: 100, TotalTaxMinorUnits: taxIn(openItemCode), VATCodeID: codeRef(codeOf, openItemCode)},
		} {
			li.TenantID, li.SalesOrderID, li.TotalIncludesTax, li.CreatedAt = tid, order.ID, true, now
			require.NoError(t, lines.Create(ctx, &li))
		}
		return origins.Save(ctx, &integrationsDomain.SalesOrderOrigin{TenantID: tid, SalesOrderID: order.ID,
			Origin: integrationsDomain.OriginPOS, ExternalOrderID: "till-1", CreatedAt: now})
	}))

	svc := invoicehandler.NewService(db, outbox)
	applier := orderrules.NewApplier(orderrules.Deps{DB: db, Rules: rules, Settings: rules, Orders: orders,
		Origins: appintegrations.NewSalesOrderOrigins(origins), Activities: repositories.NewSalesOrderActivityRepo(db),
		Invoices: svc, Outbox: outbox, VATCodes: repositories.NewVATCodeRepo(db)})
	return tillSale{ctx: ctx, db: db, svc: svc, applier: applier, orderID: orderID, ledger: ledger, now: now}
}

// taxIn is the VAT in the open item's 1.00 at its code.
func taxIn(code string) int64 {
	if code == "sales_low" {
		return 8
	}
	return 0
}

func codeRef(codes map[string]string, key string) *string {
	id := codes[key]
	return &id
}
