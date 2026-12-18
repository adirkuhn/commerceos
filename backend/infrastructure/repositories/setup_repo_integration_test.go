//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appsetup "github.com/adirkuhn/commerceos/application/setup"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/setup"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func setupService(gdb *gorm.DB, outbox *eventrecordtest.Outbox) *appsetup.Service {
	return appsetup.NewService(appsetup.Deps{
		DB: gdb, Store: repositories.NewSetupRepo(), Modules: repositories.NewModuleRepo(gdb),
		Profiles: repositories.NewCompanyProfileRepo(gdb), Settings: repositories.NewTenantSettingsRepo(gdb), Outbox: outbox,
	})
}

func stepStatus(c setup.Checklist, s setup.Step) setup.Status {
	for _, it := range c.Items {
		if it.Step == s {
			return it.Status
		}
	}
	return ""
}

func TestSetupChecklist_ReadsTheShopsRealState(t *testing.T) {
	t.Parallel()
	gdb, dsn := newIntegrationDBAndDSN(t)
	// The service runs as the app role, so row level security keeps the
	// shops apart as in production; fixtures go in as the owner.
	app := newAppRoleDB(t, dsn)
	outbox := &eventrecordtest.Outbox{}
	svc := setupService(app, outbox)
	tid, base := newTestTenant()
	ctx := tenant.WithRole(base, tenant.RoleCustomerOwner)
	_, otherBase := newTestTenant()
	other := tenant.WithRole(otherBase, tenant.RoleCustomerOwner)

	// Financial (and invoices, which it builds on) on, so every step shows.
	require.NoError(t, tenant.WithTenant(ctx, app, func(ctx context.Context) error {
		mods := repositories.NewModuleRepo(app)
		require.NoError(t, mods.SetChoice(ctx, settings.ModuleInvoices, true, time.Now()))
		return mods.SetChoice(ctx, settings.ModuleFinancial, true, time.Now())
	}))

	c, err := svc.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, 10, c.Total)
	assert.Equal(t, 2, c.Done, "only the modules were chosen; no orders, so no payment methods to map")
	for _, s := range []setup.Step{setup.StepEmail, setup.StepLayout, setup.StepChart, setup.StepPeriods, setup.StepBank, setup.StepWorkflow} {
		assert.Equal(t, setup.Todo, stepStatus(c, s), s)
	}

	// The shop sets itself up, row by row (the test connects as the owner).
	acct := "33333333-3333-3333-3333-333333333333"
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO integration_connections (tenant_id, provider, store_url, consumer_key, consumer_secret_encrypted, status)
		  VALUES (?, 'email', 'smtp.example.com', 'mailer', '', 'error')`, []any{tid}},
		{`INSERT INTO document_layouts (tenant_id, kind, name, style, accent_color, font, logo_side, address_side, logo_type, logo_data)
		  VALUES (?, 'invoice', 'Standard', 'classic', '#112233', 'sans', 'left', 'right', 'image/png', '\x89504e47'::bytea)`, []any{tid}},
		{`INSERT INTO chart_setups (tenant_id, scheme) VALUES (?, '')`, []any{tid}},
		{`INSERT INTO bookkeeping_settings (tenant_id) VALUES (?)`, []any{tid}},
		{`INSERT INTO financial_accounts (id, tenant_id, name, kind, iban, currency) VALUES (?, ?, 'Bank', 'bank', 'NL91ABNA0417164300', 'EUR')`, []any{acct, tid}},
		{`INSERT INTO invoice_workflows (tenant_id, name, payment_term_days, is_default, created_at, updated_at)
		  VALUES (?, 'Standard', 14, TRUE, now() - interval '1 day', now())`, []any{tid}},
	} {
		require.NoError(t, gdb.Exec(q.sql, q.args...).Error, q.sql)
	}

	c, err = svc.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, setup.Attention, stepStatus(c, setup.StepEmail), "the connection fails")
	assert.Equal(t, setup.Done, stepStatus(c, setup.StepLayout))
	assert.Equal(t, setup.Done, stepStatus(c, setup.StepChart))
	assert.Equal(t, setup.Done, stepStatus(c, setup.StepPeriods))
	assert.Equal(t, setup.Todo, stepStatus(c, setup.StepBank), "an account without statements")
	assert.Equal(t, setup.Done, stepStatus(c, setup.StepWorkflow))

	require.NoError(t, gdb.Exec(`UPDATE integration_connections SET status = 'connected' WHERE tenant_id = ?`, tid).Error)
	require.NoError(t, gdb.Exec(`INSERT INTO bank_imports (tenant_id, account_id, format, added, skipped) VALUES (?, ?, 'camt', 1, 0)`, tid, acct).Error)

	c, err = svc.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, setup.Done, stepStatus(c, setup.StepEmail))
	assert.Equal(t, setup.Done, stepStatus(c, setup.StepBank))
	assert.Equal(t, 8, c.Done, "the company profile and the timezone are left")

	// Another shop sees none of it.
	oc, err := svc.Get(other)
	require.NoError(t, err)
	assert.Equal(t, 0, oc.Done)
	assert.Equal(t, 5, oc.Total)

	// Hiding and showing again, kept per shop.
	c, err = svc.Dismiss(ctx)
	require.NoError(t, err)
	require.NotNil(t, c.DismissedAt)
	c, err = svc.Dismiss(ctx)
	require.NoError(t, err)
	require.NotNil(t, c.DismissedAt, "hiding twice is fine")
	oc, err = svc.Get(other)
	require.NoError(t, err)
	assert.Nil(t, oc.DismissedAt)
	c, err = svc.Restore(ctx)
	require.NoError(t, err)
	assert.Nil(t, c.DismissedAt)

	// Keeping the other shop's modules as they are saves every one.
	oc, err = svc.KeepModules(other)
	require.NoError(t, err)
	assert.Equal(t, setup.Done, stepStatus(oc, setup.StepModules))
	require.NoError(t, tenant.WithTenant(other, app, func(ctx context.Context) error {
		choices, err := repositories.NewModuleRepo(app).Choices(ctx)
		require.NoError(t, err)
		assert.Len(t, choices, len(settings.Modules()))
		assert.False(t, choices[settings.ModuleFinancial])
		assert.True(t, choices[settings.ModuleSales])
		return nil
	}))

	assert.Equal(t, []string{"settings.setup_checklist.dismissed", "settings.setup_checklist.dismissed",
		"settings.setup_checklist.restored", "settings.modules.confirmed"}, outbox.Subjects())
}

// A payment method orders used in the last 30 days needs a place for its
// money: an account or not paid at checkout. Older orders and other
// channels' methods do not count.
func TestSetupChecklist_PaymentMethodsUsedLately(t *testing.T) {
	t.Parallel()
	gdb, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	svc := setupService(app, &eventrecordtest.Outbox{})
	_, base := newTestTenant()
	ctx := tenant.WithRole(base, tenant.RoleCustomerOwner)
	_, warehouseID := seedProductSKUWarehouse(t, gdb, ctx)
	now := time.Now().UTC()
	in := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctx, app, fn)) }
	in(func(ctx context.Context) error {
		require.NoError(t, repositories.NewModuleRepo(app).SetChoice(ctx, settings.ModuleInvoices, true, now))
		seedPaidOrder(t, ctx, app, warehouseID, "woocommerce", "stripe_twint", "TWINT", now.AddDate(0, 0, -2))
		seedPaidOrder(t, ctx, app, warehouseID, "woocommerce", "bacs", "Bank transfer", now.AddDate(0, 0, -3))
		seedPaidOrder(t, ctx, app, warehouseID, "pos", "Card", "", now.AddDate(0, 0, -45))
		return nil
	})
	unmapped := func() setup.Status {
		c, err := svc.Get(ctx)
		require.NoError(t, err)
		return stepStatus(c, setup.StepPaymentMethods)
	}
	assert.Equal(t, setup.Attention, unmapped())

	pm := repositories.NewPaymentMethodRepo(app)
	in(func(ctx context.Context) error {
		return pm.Save(ctx, []paymentmethods.Method{{Channel: "woocommerce", Code: "BACS", NotPaidAtCheckout: true},
			{Channel: "pos", Code: "stripe_twint", NotPaidAtCheckout: true}})
	})
	assert.Equal(t, setup.Attention, unmapped(), "set at the till, not in the webshop")

	in(func(ctx context.Context) error {
		return pm.Save(ctx, []paymentmethods.Method{{Channel: "woocommerce", Code: "stripe_twint", Name: "TWINT"}})
	})
	assert.Equal(t, setup.Attention, unmapped(), "named, but no place for its money")

	in(func(ctx context.Context) error {
		return pm.Save(ctx, []paymentmethods.Method{{Channel: "woocommerce", Code: "stripe_twint", NotPaidAtCheckout: true}})
	})
	assert.Equal(t, setup.Done, unmapped(), "the till's card was used 45 days ago")
}
