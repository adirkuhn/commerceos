package orderrules_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	"github.com/adirkuhn/commerceos/application/orderrules"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/invoices"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	conn, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	require.NoError(t, err)
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 10; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	return db
}

type rules []workflows.OrderRule

func (r rules) ListRules(context.Context, string) ([]workflows.OrderRule, error) { return r, nil }
func (r rules) EnabledRules(context.Context) ([]workflows.OrderRule, error) {
	out := []workflows.OrderRule{}
	for _, x := range r {
		if x.Enabled {
			out = append(out, x)
		}
	}
	return out, nil
}
func (r rules) GetRule(context.Context, string) (*workflows.OrderRule, error) { return nil, nil }
func (r rules) CreateRule(context.Context, *workflows.OrderRule) error        { return nil }
func (r rules) UpdateRule(context.Context, *workflows.OrderRule) error        { return nil }
func (r rules) DeleteRule(context.Context, string) error                      { return nil }

type orders map[string]*oms.SalesOrder

func (o orders) FindByID(_ context.Context, id string) (*oms.SalesOrder, error) {
	if x, ok := o[id]; ok {
		return x, nil
	}
	return nil, oms.ErrSalesOrderNotFound
}

// methods are the shop's payment methods, by channel:code.
type methods map[string]paymentmethods.Method

func (m methods) MethodFor(_ context.Context, channel, code string) (*paymentmethods.Method, error) {
	if x, ok := m[channel+":"+strings.ToLower(code)]; ok {
		return &x, nil
	}
	return nil, nil
}

type origins map[string]integrationsDomain.Origin

func (o origins) Of(_ context.Context, id string) (*integrationsDomain.SalesOrderOrigin, error) {
	if x, ok := o[id]; ok {
		return &integrationsDomain.SalesOrderOrigin{SalesOrderID: id, Origin: x}, nil
	}
	return nil, integrationsDomain.ErrSalesOrderOriginNotFound
}

type activities struct{ list []oms.SalesOrderActivity }

func (a *activities) Create(_ context.Context, x *oms.SalesOrderActivity) error {
	a.list = append(a.list, *x)
	return nil
}
func (a *activities) ListBySalesOrder(context.Context, string) ([]oms.SalesOrderActivity, error) {
	return a.list, nil
}
func (a *activities) ListByUser(context.Context, string) ([]oms.SalesOrderActivity, error) {
	return nil, nil
}

// vatCodes are the shop's VAT codes.
type vatCodes []vat.Code

func (c vatCodes) List(context.Context) ([]vat.Code, error) { return c, nil }

type fakeInvoices struct {
	byOrder map[string]*invoices.Invoice
	// looked lists the orders whose invoice was asked for.
	looked     []string
	createErr  error
	issueErr   error
	payErr     error
	workflowID string
	terms      appinvoices.OrderTerms
	issued     []string
	// issuedPaid are those issued with the paid payment text, their
	// payment recorded with them.
	issuedPaid []string
	// settled are the invoices their order's payment was recorded on.
	settled []string
	// lines are the lines the invoice it makes has.
	lines []invoices.Line
}

func (f *fakeInvoices) FindBySalesOrder(_ context.Context, id string) (*invoices.Invoice, error) {
	f.looked = append(f.looked, id)
	if x, ok := f.byOrder[id]; ok {
		return x, nil
	}
	return nil, invoices.ErrNotFound
}
func (f *fakeInvoices) FromOrderUnder(_ context.Context, id string, terms appinvoices.OrderTerms) (*invoices.Invoice, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	if _, ok := f.byOrder[id]; ok {
		return nil, invoices.ErrOrderAlreadyInvoiced
	}
	f.workflowID, f.terms = *terms.WorkflowID, terms
	inv := &invoices.Invoice{ID: "inv-" + id, Status: invoices.Draft, SalesOrderID: &id, Lines: f.lines}
	f.byOrder[id] = inv
	return inv, nil
}
func (f *fakeInvoices) Issue(_ context.Context, id string) (*invoices.Invoice, error) {
	if f.issueErr != nil {
		return nil, f.issueErr
	}
	f.issued = append(f.issued, id)
	day := now.Truncate(24 * time.Hour)
	return &invoices.Invoice{ID: id, Status: invoices.Issued, IssueDate: &day}, nil
}

// IssueSettled issues the invoice and records its order's payment in
// one go; payErr is why that payment cannot be recorded, and the invoice
// is then issued as any other.
func (f *fakeInvoices) IssueSettled(ctx context.Context, id string) (*invoices.Invoice, error, error) {
	inv, err := f.Issue(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if f.payErr != nil {
		return inv, f.payErr, nil
	}
	f.issuedPaid = append(f.issuedPaid, id)
	f.settled = append(f.settled, id)
	return inv, nil, nil
}

// fakeSettings are the shop's rule settings.
type fakeSettings struct {
	s workflows.RuleSettings
}

func (f *fakeSettings) RuleSettings(context.Context) (workflows.RuleSettings, error) { return f.s, nil }
func (f *fakeSettings) SaveRuleSettings(_ context.Context, s workflows.RuleSettings) error {
	f.s = s
	return nil
}

type fakeMailer struct {
	err  error
	sent []string
}

func (m *fakeMailer) SendInvoiceByItself(_ context.Context, id string) error {
	if m.err != nil {
		return m.err
	}
	m.sent = append(m.sent, id)
	return nil
}

type fakeNotifier struct {
	got []appnotifications.CreateNotificationInput
}

func (n *fakeNotifier) Execute(_ context.Context, in appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error) {
	n.got = append(n.got, in)
	return &notificationsDomain.Notification{}, nil
}

type world struct {
	inv    *fakeInvoices
	mail   *fakeMailer
	notes  *fakeNotifier
	acts   *activities
	outbox *eventrecordtest.Outbox
	rules  rules
	orders orders
	from   origins
	set    *fakeSettings
	pay    methods
	codes  vatCodes
}

func newWorld() *world {
	day := now.Truncate(24 * time.Hour)
	return &world{
		inv: &fakeInvoices{byOrder: map[string]*invoices.Invoice{}}, mail: &fakeMailer{}, notes: &fakeNotifier{},
		acts: &activities{}, outbox: &eventrecordtest.Outbox{},
		rules: rules{{ID: "r-1", WorkflowID: "wf-shop", Name: "Woo shipped", Enabled: true, ActiveFrom: &day,
			Sources: []oms.SalesOrderSource{oms.SalesOrderSourceWooCommerce}, TriggerStatus: oms.SalesOrderStatusShipped,
			Action: workflows.RuleIssue, SendEmail: true, Settle: true, HoldZeroVAT: true}},
		orders: orders{"o-1": {ID: "o-1", Number: "CO-1", Status: oms.SalesOrderStatusShipped, PaymentMethod: "ideal", CreatedAt: now}},
		from:   origins{"o-1": integrationsDomain.OriginWooCommerce},
		set:    &fakeSettings{},
		pay:    methods{},
		codes:  vatCodes{},
	}
}

// posWorld is a paid sale at the till, without a customer, under a rule
// that issues and settles it.
func posWorld() *world {
	w := newWorld()
	w.rules[0].Name, w.rules[0].Sources, w.rules[0].TriggerStatus = "POS", []oms.SalesOrderSource{oms.SalesOrderSourcePOS}, oms.SalesOrderStatusCompleted
	w.rules[0].SendEmail, w.rules[0].Settle = false, true
	w.orders["o-1"] = &oms.SalesOrder{ID: "o-1", Number: "POS-1", Status: oms.SalesOrderStatusCompleted, PaymentMethod: "Revolut",
		TotalMinorUnits: 798, CreatedAt: now}
	w.from["o-1"] = integrationsDomain.OriginPOS
	w.set.s = workflows.RuleSettings{WalkInName: "Kassaverkoop"}
	return w
}

func (w *world) applier(t *testing.T) *orderrules.Applier {
	return orderrules.NewApplier(orderrules.Deps{DB: mockDB(t), Rules: w.rules, Orders: w.orders, Origins: w.from, Methods: w.pay,
		Settings: w.set, Activities: w.acts, Invoices: w.inv, Mailer: w.mail, Notifier: w.notes, Outbox: w.outbox, VATCodes: w.codes, Now: func() time.Time { return now }})
}

func ctx() context.Context { return tenant.WithTenantID(context.Background(), "t-1") }

func TestApply_IssuesAndEmailsUnderTheRulesWorkflow(t *testing.T) {
	w := newWorld()

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	assert.Equal(t, "wf-shop", w.inv.workflowID)
	assert.Equal(t, []string{"inv-o-1"}, w.inv.issued)
	assert.Equal(t, []string{"inv-o-1"}, w.mail.sent)
	require.Len(t, w.acts.list, 1)
	assert.Equal(t, oms.ActivityTypeInvoiceByRule, w.acts.list[0].ActivityType)
	assert.Equal(t, "Invoice made by rule Woo shipped", w.acts.list[0].Summary)
	assert.Equal(t, oms.SystemUserID, w.acts.list[0].UserID)
	e, err := w.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "invoices.order_rule.applied", e.Subject)
	assert.Empty(t, w.notes.got)
}

func TestApply_OnceOnly(t *testing.T) {
	w := newWorld()
	a := w.applier(t)
	require.NoError(t, a.Apply(ctx(), "o-1"))

	require.NoError(t, a.Apply(ctx(), "o-1"))
	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	assert.Len(t, w.inv.issued, 1)
	assert.Len(t, w.mail.sent, 1)
	assert.Len(t, w.acts.list, 1)
}

func TestApply_LeavesOrdersNoRuleMatches(t *testing.T) {
	cases := map[string]func(w *world){
		"other status":    func(w *world) { w.orders["o-1"].Status = oms.SalesOrderStatusProcessing },
		"other channel":   func(w *world) { w.from["o-1"] = integrationsDomain.OriginBol },
		"no origin":       func(w *world) { delete(w.from, "o-1") },
		"before the rule": func(w *world) { w.orders["o-1"].CreatedAt = now.AddDate(0, 0, -1) },
		"rule off":        func(w *world) { w.rules[0].Enabled = false },
		"unknown order":   func(w *world) { delete(w.orders, "o-1") },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			edit(w)
			require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))
			assert.Empty(t, w.inv.byOrder)
			assert.Empty(t, w.acts.list)
			assert.Equal(t, []string{"o-1"}, w.inv.looked,
				"its invoice is looked for whatever the rules, so one recorded from elsewhere is linked")
		})
	}
}

// A rule that picks orders by the shop's payment methods (#92) matches a
// code it does not list once the shop set that code's account.
func TestApply_PicksByTheShopsPaymentMethods(t *testing.T) {
	stripe := "fa-stripe"
	w := newWorld()
	w.rules[0].PaidAtCheckout = true
	w.orders["o-1"].PaymentMethod = "stripe_twint"

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))
	assert.Empty(t, w.inv.byOrder, "a code the shop did not set: no rule picks it")

	w.pay["woocommerce:stripe_twint"] = paymentmethods.Method{Channel: "woocommerce", Code: "stripe_twint", Kind: paymentmethods.KindCardOnline, AccountID: &stripe}
	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))
	assert.Contains(t, w.inv.byOrder, "o-1", "set: paid at checkout")

	w = newWorld()
	w.rules[0].PaymentKinds = []string{"card_online"}
	w.orders["o-1"].PaymentMethod = "STRIPE_TWINT"
	w.pay["woocommerce:stripe_twint"] = paymentmethods.Method{Channel: "woocommerce", Code: "stripe_twint", Kind: paymentmethods.KindCardOnline}
	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))
	assert.Contains(t, w.inv.byOrder, "o-1", "by kind")

	w = newWorld()
	w.rules[0].PaymentKinds = []string{"card_online"}
	w.pay["pos:ideal"] = paymentmethods.Method{Channel: "pos", Code: "ideal", Kind: paymentmethods.KindCardOnline}
	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))
	assert.Empty(t, w.inv.byOrder, "the method of another channel")
}

func TestApply_DraftOnly(t *testing.T) {
	w := newWorld()
	w.rules[0].Action, w.rules[0].SendEmail = workflows.RuleDraft, false

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	assert.Contains(t, w.inv.byOrder, "o-1")
	assert.Empty(t, w.inv.issued)
	assert.Empty(t, w.mail.sent)
}

func TestApply_AnOrderInvoicedByHandIsLeftAlone(t *testing.T) {
	w := newWorld()
	w.inv.byOrder["o-1"] = &invoices.Invoice{ID: "own"}

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	assert.Empty(t, w.inv.issued)
	assert.Empty(t, w.acts.list)
}

func TestApply_FailingStepsTellTheShopAndAreNotRetried(t *testing.T) {
	t.Run("issue refused", func(t *testing.T) {
		w := newWorld()
		w.inv.issueErr = invoices.ErrBillToMissing

		require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

		assert.Contains(t, w.inv.byOrder, "o-1", "the draft stays to finish by hand")
		assert.Empty(t, w.mail.sent)
		require.Len(t, w.notes.got, 1)
		assert.Equal(t, notificationsDomain.TypeOrderRuleFailed, w.notes.got[0].Type)
		assert.Equal(t, "/invoices/inv-o-1", w.notes.got[0].Link)
		assert.Equal(t, "CO-1", w.notes.got[0].Params["number"])
		require.Len(t, w.acts.list, 1)
		assert.Equal(t, oms.ActivityTypeInvoiceRuleFailed, w.acts.list[0].ActivityType)
		assert.Contains(t, string(w.acts.list[0].Metadata), `"step":"issue"`)
		e, err := w.outbox.Only()
		require.NoError(t, err)
		assert.Equal(t, "invoices.order_rule.failed", e.Subject)
	})
	t.Run("email fails", func(t *testing.T) {
		w := newWorld()
		w.mail.err = errors.New("smtp: no recipient")

		require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

		assert.Len(t, w.inv.issued, 1)
		require.Len(t, w.notes.got, 1)
		assert.Equal(t, "no recipient", w.notes.got[0].Params["error"])
		assert.Contains(t, string(w.acts.list[0].Metadata), `"step":"email"`)
	})
	t.Run("create refused", func(t *testing.T) {
		w := newWorld()
		w.inv.createErr = invoices.ErrBillToMissing

		require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

		require.Len(t, w.notes.got, 1)
		assert.Equal(t, "/sales-orders/o-1", w.notes.got[0].Link)
	})
}

func TestApply_RetriesWhenNothingWasMadeYet(t *testing.T) {
	w := newWorld()
	w.inv.createErr = errors.New("connection reset")

	assert.Error(t, w.applier(t).Apply(ctx(), "o-1"))
	assert.Empty(t, w.notes.got)
}

func TestApply_EventsCarryNoPersonalData(t *testing.T) {
	w := newWorld()
	w.rules[0].Name = "Jan Voorbeeld's rule"
	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))
	e, err := w.outbox.Only()
	require.NoError(t, err)
	assert.NotContains(t, fmt.Sprint(e.Payload), "Jan", "the rule is named by id; the order by its entity id")
}

func TestApply_AWalkInSaleIsAddressedToTheShopsName(t *testing.T) {
	w := posWorld()

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	assert.Equal(t, appinvoices.OrderTerms{WorkflowID: str("wf-shop"), WalkIn: true, WalkInName: "Kassaverkoop"}, w.inv.terms)
	assert.Equal(t, []string{"inv-o-1"}, w.inv.issued)
}

func TestApply_SettlesAPaidOrderOnItsPaymentMethodsAccount(t *testing.T) {
	w := posWorld()

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	// What is recorded (date, amount, account, note) is the invoices'
	// IssueSettled, the same as issuing by hand.
	assert.Equal(t, []string{"inv-o-1"}, w.inv.settled)
	assert.Equal(t, []string{"inv-o-1"}, w.inv.issuedPaid, "issued with the paid payment text")
	require.Len(t, w.acts.list, 1)
	assert.Equal(t, oms.ActivityTypeInvoiceByRule, w.acts.list[0].ActivityType)
	assert.Contains(t, string(w.acts.list[0].Metadata), `"paid":true`)
	assert.Empty(t, w.notes.got)
}

func TestApply_LeavesAnUnpaidOrderOpen(t *testing.T) {
	w := posWorld()
	w.rules[0].TriggerStatus = oms.SalesOrderStatusOnHold
	w.orders["o-1"].Status = oms.SalesOrderStatusOnHold

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	assert.Equal(t, []string{"inv-o-1"}, w.inv.issued)
	assert.Empty(t, w.inv.settled)
	assert.Empty(t, w.inv.issuedPaid, "asks to be paid")
	assert.Contains(t, string(w.acts.list[0].Metadata), `"paid":false`)
	assert.Empty(t, w.notes.got)
}

func TestApply_ARuleThatDoesNotSettleRecordsNoPayment(t *testing.T) {
	w := posWorld()
	w.rules[0].Settle = false

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	assert.Empty(t, w.inv.settled)
	assert.Empty(t, w.inv.issuedPaid, "nothing recorded, so it asks to be paid")
}

func TestApply_SettlingThatCannotBeBookedLeavesTheInvoiceIssuedAndTellsTheShop(t *testing.T) {
	cases := map[string]struct {
		edit func(*world)
		code string
	}{
		"no account for the method": {func(w *world) { w.inv.payErr = paymentmethods.ErrNoAccount }, "PAYMENT_METHOD_NO_ACCOUNT"},
		"account not in the books":  {func(w *world) { w.inv.payErr = paymentmethods.ErrAccountNotBooked }, "PAYMENT_METHOD_ACCOUNT_NOT_BOOKED"},
		"amounts differ":            {func(w *world) { w.inv.payErr = invoices.ErrOrderPaymentDiffers }, "INVOICE_ORDER_PAYMENT_DIFFERS"},
		"payment refused":           {func(w *world) { w.inv.payErr = invoices.ErrPaymentNotFound }, "INVOICE_PAYMENT_NOT_FOUND"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := posWorld()
			tc.edit(w)

			require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

			assert.Equal(t, []string{"inv-o-1"}, w.inv.issued)
			assert.Empty(t, w.inv.settled)
			assert.Empty(t, w.inv.issuedPaid, "#121: issued asking to be paid, not saying it was")
			require.Len(t, w.notes.got, 1, "one notification")
			assert.Equal(t, "/invoices/inv-o-1", w.notes.got[0].Link)
			require.Len(t, w.acts.list, 1)
			assert.Equal(t, oms.ActivityTypeInvoiceRuleFailed, w.acts.list[0].ActivityType)
			assert.Contains(t, string(w.acts.list[0].Metadata), `"step":"payment"`)
			assert.Contains(t, string(w.acts.list[0].Metadata), tc.code)
		})
	}
}

// A rule saved before #205 can email without recording the payment. On a
// paid order that would email "please pay": the invoice stays a draft and
// the shop is told, never the customer.
func TestApply_AnOldEmailRuleWithoutSettleHoldsAPaidOrder(t *testing.T) {
	w := posWorld()
	w.rules[0].SendEmail, w.rules[0].Settle = true, false

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	assert.Empty(t, w.mail.sent, "no email")
	assert.Empty(t, w.inv.issued, "not issued asking to be paid")
	assert.Equal(t, invoices.Draft, w.inv.byOrder["o-1"].Status)
	require.Len(t, w.acts.list, 1)
	assert.Equal(t, oms.ActivityTypeInvoiceRuleHeld, w.acts.list[0].ActivityType)
	assert.JSONEq(t, `{"rule_name":"POS","invoice_id":"inv-o-1","reason":"email_needs_settle"}`, string(w.acts.list[0].Metadata))
	require.Len(t, w.notes.got, 1)
	assert.Equal(t, notificationsDomain.TypeOrderRuleHeldUnsettled, w.notes.got[0].Type)
	assert.Equal(t, "/invoices/inv-o-1", w.notes.got[0].Link)
	e, err := w.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "invoices.order_rule.held", e.Subject)
	assert.Contains(t, fmt.Sprint(e.Payload), "email_needs_settle")
}

// The same old rule on an unpaid order issues and emails it, asking to be
// paid, as it always did.
func TestApply_AnOldEmailRuleWithoutSettleStillEmailsAnUnpaidOrder(t *testing.T) {
	w := posWorld()
	w.rules[0].SendEmail, w.rules[0].Settle = true, false
	w.rules[0].TriggerStatus = oms.SalesOrderStatusOnHold
	w.orders["o-1"].Status = oms.SalesOrderStatusOnHold

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	assert.Equal(t, []string{"inv-o-1"}, w.inv.issued)
	assert.Equal(t, []string{"inv-o-1"}, w.mail.sent)
	assert.Empty(t, w.notes.got)
}

func str(s string) *string { return &s }

// zeroRated is an invoice's lines: one at 9%, and a priced one at 0%.
func zeroRated() []invoices.Line {
	low, zero := "sales-low", "sales-zero"
	return []invoices.Line{
		{QuantityMilli: 1000, UnitPriceMinor: 299, VATCodeID: &low, VATRateBasisPoints: 900},
		{QuantityMilli: 1000, UnitPriceMinor: 100, VATCodeID: &zero},
	}
}

func TestApply_AnInvoiceWithA0PercentLineStaysADraft(t *testing.T) {
	w := posWorld()
	w.rules[0].SendEmail = true
	w.inv.lines = zeroRated()

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	assert.Empty(t, w.inv.issued, "not issued")
	assert.Empty(t, w.inv.settled, "not settled")
	assert.Empty(t, w.mail.sent, "not emailed")
	assert.Equal(t, invoices.Draft, w.inv.byOrder["o-1"].Status)
	require.Len(t, w.acts.list, 1)
	assert.Equal(t, oms.ActivityTypeInvoiceRuleHeld, w.acts.list[0].ActivityType)
	assert.Equal(t, "Rule POS kept the invoice as draft: 1 line(s) at 0% VAT", w.acts.list[0].Summary)
	assert.JSONEq(t, `{"rule_name":"POS","invoice_id":"inv-o-1","lines":1}`, string(w.acts.list[0].Metadata))
	require.Len(t, w.notes.got, 1, "the shop is told, as when a rule fails")
	assert.Equal(t, notificationsDomain.TypeOrderRuleHeld, w.notes.got[0].Type)
	assert.Equal(t, "/invoices/inv-o-1", w.notes.got[0].Link)
	assert.Equal(t, map[string]any{"number": "POS-1", "rule": "POS", "lines": 1}, w.notes.got[0].Params)
	e, err := w.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "invoices.order_rule.held", e.Subject)

	// The same event again makes no second invoice and tells nothing more.
	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))
	assert.Len(t, w.acts.list, 1)
	assert.Len(t, w.notes.got, 1)
	assert.Empty(t, w.inv.issued)
}

func TestApply_ADraftRuleKeepsItsDraftWhateverTheVAT(t *testing.T) {
	w := posWorld()
	w.rules[0].Action = workflows.RuleDraft
	w.inv.lines = zeroRated()

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	require.Len(t, w.acts.list, 1)
	assert.Equal(t, oms.ActivityTypeInvoiceByRule, w.acts.list[0].ActivityType, "as before")
	assert.Empty(t, w.notes.got)
}

func TestApply_AllLinesTaxedIssuesAndSettles(t *testing.T) {
	w := posWorld()
	low := "sales-low"
	w.inv.lines = []invoices.Line{{QuantityMilli: 1000, UnitPriceMinor: 798, VATCodeID: &low, VATRateBasisPoints: 900}}

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	assert.Equal(t, []string{"inv-o-1"}, w.inv.issued)
	require.Len(t, w.inv.settled, 1)
	assert.Empty(t, w.notes.got)
}

func TestApply_ARuleNotHoldingZeroVATIssuesWhateverTheVAT(t *testing.T) {
	w := posWorld()
	w.rules[0].HoldZeroVAT = false
	w.inv.lines = zeroRated()

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

	assert.Equal(t, []string{"inv-o-1"}, w.inv.issued)
	require.Len(t, w.inv.settled, 1)
	assert.Empty(t, w.notes.got)
	require.Len(t, w.acts.list, 1)
	assert.Equal(t, oms.ActivityTypeInvoiceByRule, w.acts.list[0].ActivityType)
}

func TestApply_LinesZeroRatedOnPurposeDoNotHoldTheInvoice(t *testing.T) {
	export, plain := "sales-export", "sales-zero"
	codes := vatCodes{
		{ID: export, Key: "sales_export", Kind: vat.Sales},
		{ID: "sales-eu", Key: "sales_eu", Kind: vat.Sales},
		{ID: plain, Key: "sales_zero", Kind: vat.Sales},
	}
	line := func(code string) invoices.Line {
		return invoices.Line{QuantityMilli: 1000, UnitPriceMinor: 798, VATCodeID: &code}
	}

	t.Run("export and reverse charge are issued", func(t *testing.T) {
		w := posWorld()
		w.codes = codes
		w.inv.lines = []invoices.Line{line(export), line("sales-eu")}

		require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

		assert.Equal(t, []string{"inv-o-1"}, w.inv.issued)
		assert.Empty(t, w.notes.got)
	})
	t.Run("a plain 0% line next to them still holds it", func(t *testing.T) {
		w := posWorld()
		w.codes = codes
		w.inv.lines = []invoices.Line{line(export), line(plain)}

		require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))

		assert.Empty(t, w.inv.issued)
		require.Len(t, w.acts.list, 1)
		assert.Equal(t, "Rule POS kept the invoice as draft: 1 line(s) at 0% VAT", w.acts.list[0].Summary)
	})
}

// An order whose goods were all refunded has nothing to invoice (#295):
// the rule makes none, quietly -- no failure for the shop to act on.
func TestApply_AnOrderRefundedInFullIsLeftWithoutInvoice(t *testing.T) {
	w := newWorld()
	w.inv.createErr = fmt.Errorf("invoiceOrder: %w", invoices.ErrOrderFullyRefunded)

	require.NoError(t, w.applier(t).Apply(ctx(), "o-1"))
	assert.Empty(t, w.notes.got)
	assert.Empty(t, w.inv.issued)
}
