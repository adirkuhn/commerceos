package invoices_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// An invoice made from a paid order records the order's payment when it is
// issued (#91): by hand always, by a rule when it settles. Same code.

// fakeBookings are the shop's payment methods by channel:code.
type fakeBookings map[string]*paymentmethods.Booking

func (f fakeBookings) BookingFor(_ context.Context, channel, code string) (paymentmethods.Booking, error) {
	if b, ok := f[channel+":"+strings.ToLower(code)]; ok {
		if b.AccountID == "" && !b.NotPaidAtCheckout {
			return paymentmethods.Booking{Name: b.Name}, paymentmethods.ErrNoAccount
		}
		return *b, nil
	}
	return paymentmethods.Booking{}, paymentmethods.ErrNoAccount
}

type fakeOrigins map[string]integrationsDomain.Origin

func (f fakeOrigins) Of(_ context.Context, id string) (*integrationsDomain.SalesOrderOrigin, error) {
	if o, ok := f[id]; ok {
		return &integrationsDomain.SalesOrderOrigin{SalesOrderID: id, Origin: o}, nil
	}
	return nil, integrationsDomain.ErrSalesOrderOriginNotFound
}

type fakeLocks periods.Lock

func (f fakeLocks) Lock(context.Context) (periods.Lock, error) { return periods.Lock(f), nil }

// orderGross is what orderDeps' order comes to on its invoice.
const orderGross = 2500 + 225 + 1000 + 210 + 495 + 104

type settleSetup struct {
	d        deps
	bookings fakeBookings
	origins  fakeOrigins
	lock     periods.Lock
	texts    *fixedTexts
}

// paidWebshopOrder is orderDeps' order paid online with revolut_cc on 20
// November at 23:30 UTC: 21 November in Amsterdam.
func paidWebshopOrder() *settleSetup {
	d := orderDeps()
	paid := time.Date(2026, 11, 20, 23, 30, 0, 0, time.UTC)
	d.orders.order.Status, d.orders.order.PaymentMethod, d.orders.order.DatePaid = oms.SalesOrderStatusProcessing, "revolut_cc", &paid
	d.orders.order.TotalMinorUnits = orderGross
	d.orders.order.OccurredAt = time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	revolut := "ledger-1003020"
	return &settleSetup{d: d, texts: &fixedTexts{},
		bookings: fakeBookings{"woocommerce:revolut_cc": {AccountID: "fa-revolut", LedgerAccountID: &revolut}, "pos:card": {AccountID: "fa-revolut", LedgerAccountID: &revolut}},
		origins:  fakeOrigins{"order-1": integrationsDomain.OriginWooCommerce}}
}

func (s *settleSetup) service(t *testing.T) *appinvoices.Service {
	shop := dutchShop()
	shop.s.Timezone = "Europe/Amsterdam"
	return appinvoices.NewService(manyTx(t), s.d.repo, s.d.customers, s.d.orders, dutchCodes(), shop, s.d.outbox).
		WithClock(func() time.Time { return today }).WithPaymentTexts(s.texts).
		WithOrderPayments(appinvoices.OrderPayments{Bookings: s.bookings, Origins: s.origins, Locks: fakeLocks(s.lock)})
}

// issuedByHand makes the order's invoice and issues it by hand.
func (s *settleSetup) issuedByHand(t *testing.T) (*appinvoices.Service, *invoices.Invoice) {
	t.Helper()
	svc := s.service(t)
	draft, err := svc.FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	inv, err := svc.IssueByHand(shopCtx(), draft.ID)
	require.NoError(t, err)
	require.Equal(t, invoices.Issued, inv.Status)
	return svc, inv
}

func orderPayment(t *testing.T, svc *appinvoices.Service, id string) *appinvoices.OrderPayment {
	t.Helper()
	p, err := svc.OrderPayment(shopCtx(), id)
	require.NoError(t, err)
	return p
}

func TestIssueByHand_aPaidOrdersInvoiceRecordsItsPayment(t *testing.T) {
	s := paidWebshopOrder()

	svc, inv := s.issuedByHand(t)

	require.Len(t, inv.Payments, 1)
	p := inv.Payments[0]
	assert.Equal(t, time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC), p.PaidOn, "the order's paid date, in the shop's timezone")
	assert.Equal(t, int64(orderGross), p.AmountMinor, "the invoice's total incl. VAT")
	assert.Equal(t, inv.Totals().Gross, p.AmountMinor)
	require.NotNil(t, p.LedgerAccountID)
	assert.Equal(t, "ledger-1003020", *p.LedgerAccountID, "the method's account")
	assert.Equal(t, "Webshop revolut_cc, order CO-1042", p.Note)
	assert.Nil(t, p.BankTransactionID)
	assert.Equal(t, int64(0), inv.Settlement(today).Balance, "paid")
	assert.Equal(t, "Paid "+inv.Number, inv.PaymentText, "it keeps the paid payment text")
	assert.Equal(t, appinvoices.OrderPaymentRecorded, orderPayment(t, svc, inv.ID).State)
}

func TestIssueByHand_aTillSaleIsNotedAsOne(t *testing.T) {
	s := paidWebshopOrder()
	s.d.orders.order.PaymentMethod = "Card"
	s.origins["order-1"] = integrationsDomain.OriginPOS

	_, inv := s.issuedByHand(t)

	require.Len(t, inv.Payments, 1)
	assert.Equal(t, "Till Card, order CO-1042", inv.Payments[0].Note)
}

func TestIssueByHand_theNoteNamesTheMethodAsTheShopDoes(t *testing.T) {
	s := paidWebshopOrder()
	s.bookings["woocommerce:revolut_cc"].Name = "Revolut card"

	_, inv := s.issuedByHand(t)

	require.Len(t, inv.Payments, 1)
	assert.Equal(t, "Webshop Revolut card, order CO-1042", inv.Payments[0].Note)
}

func TestOrderPayment_namesAMethodWithoutAnAccount(t *testing.T) {
	s := paidWebshopOrder()
	s.bookings["woocommerce:revolut_cc"] = &paymentmethods.Booking{Name: "Revolut card"}
	svc, inv := s.issuedByHand(t)

	p := orderPayment(t, svc, inv.ID)

	assert.Equal(t, appinvoices.OrderPaymentNoAccount, p.State)
	assert.Equal(t, "Revolut card", p.MethodName)
	assert.Equal(t, "Webshop Revolut card, order CO-1042", p.Note)
}

func TestIssueByHand_aMethodIsTheChannels(t *testing.T) {
	s := paidWebshopOrder()
	s.d.orders.order.PaymentMethod = "Card"

	svc, inv := s.issuedByHand(t)

	assert.Empty(t, inv.Payments, "the till's card is not the webshop's")
	assert.Equal(t, appinvoices.OrderPaymentNoAccount, orderPayment(t, svc, inv.ID).State)
}

func TestIssueByHand_aMethodNotPaidAtCheckoutStaysOpen(t *testing.T) {
	s := paidWebshopOrder()
	s.d.orders.order.PaymentMethod = "invoice_later"
	s.bookings["woocommerce:invoice_later"] = &paymentmethods.Booking{NotPaidAtCheckout: true}

	svc, inv := s.issuedByHand(t)

	assert.Empty(t, inv.Payments)
	assert.Equal(t, appinvoices.OrderPaymentNotPaid, orderPayment(t, svc, inv.ID).State)
}

func TestIssueByHand_aTransferTheShopSetToAnAccountIsRecorded(t *testing.T) {
	s := paidWebshopOrder()
	s.d.orders.order.PaymentMethod = "bacs"
	s.bookings["woocommerce:bacs"] = s.bookings["woocommerce:revolut_cc"]

	_, inv := s.issuedByHand(t)

	require.Len(t, inv.Payments, 1, "the shop's payment methods decide")
}

func TestIssueByHand_aTransferNotSetStaysOpen(t *testing.T) {
	s := paidWebshopOrder()
	s.d.orders.order.PaymentMethod = "BACS"

	svc, inv := s.issuedByHand(t)

	assert.Empty(t, inv.Payments)
	assert.Equal(t, appinvoices.OrderPaymentNotPaid, orderPayment(t, svc, inv.ID).State, "not a method without an account")
}

func TestIssueByHand_anUnpaidOrderStaysOpen(t *testing.T) {
	s := paidWebshopOrder()
	s.d.orders.order.Status, s.d.orders.order.PaymentMethod, s.d.orders.order.DatePaid = oms.SalesOrderStatusOnHold, "bacs", nil

	svc, inv := s.issuedByHand(t)

	assert.Empty(t, inv.Payments)
	assert.Equal(t, "Pay "+inv.Number, inv.PaymentText)
	assert.Equal(t, appinvoices.OrderPaymentNotPaid, orderPayment(t, svc, inv.ID).State)
}

func TestIssueByHand_aMethodNotPaidAtCheckoutNeverSettles(t *testing.T) {
	for _, method := range []string{"bacs", "COD", "cheque"} {
		t.Run(method, func(t *testing.T) {
			s := paidWebshopOrder()
			s.d.orders.order.PaymentMethod = method
			s.bookings[strings.ToLower(method)] = s.bookings["revolut_cc"]

			svc, inv := s.issuedByHand(t)

			assert.Empty(t, inv.Payments, "even marked paid and mapped")
			assert.Equal(t, appinvoices.OrderPaymentNotPaid, orderPayment(t, svc, inv.ID).State)
		})
	}
}

func TestIssueByHand_aMethodWithoutAnAccountStaysOpenWithANotice(t *testing.T) {
	s := paidWebshopOrder()
	delete(s.bookings, "woocommerce:revolut_cc")

	svc, inv := s.issuedByHand(t)

	assert.Empty(t, inv.Payments)
	assert.Equal(t, "Pay "+inv.Number, inv.PaymentText, "nothing recorded: the text asking to pay")
	p := orderPayment(t, svc, inv.ID)
	assert.Equal(t, appinvoices.OrderPaymentNoAccount, p.State)
	assert.Equal(t, "revolut_cc", p.Method)
	assert.Equal(t, "woocommerce", p.Channel)

	s.bookings["woocommerce:revolut_cc"] = paidWebshopOrder().bookings["woocommerce:revolut_cc"]
	paid, err := svc.SettleFromOrder(shopCtx(), inv.ID)
	require.NoError(t, err, "once the method has an account, recorded from the invoice")
	require.Len(t, paid.Payments, 1)
	assert.Equal(t, int64(orderGross), paid.Payments[0].AmountMinor)
}

func TestIssueByHand_anAccountNotInTheBooksYet(t *testing.T) {
	s := paidWebshopOrder()
	s.bookings["woocommerce:revolut_cc"] = &paymentmethods.Booking{AccountID: "fa-revolut"}

	svc, inv := s.issuedByHand(t)

	assert.Empty(t, inv.Payments)
	assert.Equal(t, appinvoices.OrderPaymentNotBooked, orderPayment(t, svc, inv.ID).State)
}

func TestIssueByHand_amountsThatDifferMoreThanRoundingAreLeft(t *testing.T) {
	s := paidWebshopOrder()
	s.d.orders.order.TotalMinorUnits = orderGross + 4 // 3 lines: 3 cents is rounding

	svc, inv := s.issuedByHand(t)

	assert.Empty(t, inv.Payments)
	p := orderPayment(t, svc, inv.ID)
	assert.Equal(t, appinvoices.OrderPaymentDiffers, p.State)
	assert.Equal(t, int64(orderGross+4), p.OrderTotalMinor)
	assert.Equal(t, int64(orderGross), p.AmountMinor)
	_, err := svc.SettleFromOrder(shopCtx(), inv.ID)
	assert.ErrorIs(t, err, invoices.ErrOrderPaymentDiffers)
}

func TestIssueByHand_roundingRecordsTheInvoicesTotal(t *testing.T) {
	s := paidWebshopOrder()
	s.d.orders.order.TotalMinorUnits = orderGross + 3

	_, inv := s.issuedByHand(t)

	require.Len(t, inv.Payments, 1)
	assert.Equal(t, int64(orderGross), inv.Payments[0].AmountMinor)
}

func TestIssueByHand_aPaidDateInALockedPeriodTakesTheIssueDate(t *testing.T) {
	s := paidWebshopOrder()
	paid := time.Date(2026, 9, 15, 12, 0, 0, 0, time.UTC)
	filed := time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)
	s.d.orders.order.DatePaid, s.lock = &paid, periods.Lock{VATTo: &filed}

	_, inv := s.issuedByHand(t)

	require.Len(t, inv.Payments, 1)
	assert.Equal(t, *inv.IssueDate, inv.Payments[0].PaidOn, "the Q3 date would not post")
}

func TestIssueByHand_withoutAPaidDateTheOrderDate(t *testing.T) {
	s := paidWebshopOrder()
	s.d.orders.order.Status, s.d.orders.order.DatePaid = oms.SalesOrderStatusCompleted, nil

	_, inv := s.issuedByHand(t)

	require.Len(t, inv.Payments, 1)
	assert.Equal(t, time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC), inv.Payments[0].PaidOn)
}

func TestSettleFromOrder_neverTwice(t *testing.T) {
	s := paidWebshopOrder()
	svc, inv := s.issuedByHand(t)

	again, err := svc.SettleFromOrder(shopCtx(), inv.ID)

	require.NoError(t, err)
	assert.Len(t, again.Payments, 1, "an invoice with a payment is left alone")
}

func TestSettleFromOrder_aPaymentRecordedByHandFirstIsLeftAlone(t *testing.T) {
	s := paidWebshopOrder()
	delete(s.bookings, "woocommerce:revolut_cc")
	svc, inv := s.issuedByHand(t)
	_, err := svc.RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 1000})
	require.NoError(t, err)
	s.bookings["woocommerce:revolut_cc"] = paidWebshopOrder().bookings["woocommerce:revolut_cc"]

	again, err := svc.SettleFromOrder(shopCtx(), inv.ID)

	require.NoError(t, err)
	assert.Len(t, again.Payments, 1)
	assert.Equal(t, appinvoices.OrderPaymentRecorded, orderPayment(t, svc, inv.ID).State)
}

func TestIssueByHand_anInvoiceNotFromAnOrderIsJustIssued(t *testing.T) {
	s := paidWebshopOrder()
	svc := s.service(t)
	draft, err := svc.CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{coffee()}})
	require.NoError(t, err)

	inv, err := svc.IssueByHand(shopCtx(), draft.ID)

	require.NoError(t, err)
	assert.Equal(t, invoices.Issued, inv.Status)
	assert.Empty(t, inv.Payments)
	assert.Equal(t, appinvoices.OrderPaymentNone, orderPayment(t, svc, inv.ID).State)
}

func TestIssueSettled_aRuleRecordsTheSameWay(t *testing.T) {
	s := paidWebshopOrder()
	svc := s.service(t)
	draft, err := svc.FromOrderUnder(shopCtx(), "order-1", appinvoices.OrderTerms{})
	require.NoError(t, err)

	inv, unsettled, err := svc.IssueSettled(shopCtx(), draft.ID)

	require.NoError(t, err)
	require.NoError(t, unsettled)
	require.Len(t, inv.Payments, 1)
	assert.Equal(t, time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC), inv.Payments[0].PaidOn)
	assert.Equal(t, int64(orderGross), inv.Payments[0].AmountMinor)
	assert.Equal(t, "Webshop revolut_cc, order CO-1042", inv.Payments[0].Note)
	assert.Equal(t, "Paid "+inv.Number, inv.PaymentText)
}

// A rule (#121) and issuing by hand (#127) never give an invoice the paid
// text without its payment: when the payment cannot be recorded it is
// issued as any other, asking to be paid, and the rule is told why.
func TestIssueSettled_aPaymentThatCannotBeRecordedIssuesAsAnyOther(t *testing.T) {
	cases := map[string]struct {
		edit func(*settleSetup)
		why  error
	}{
		"no account for the method": {func(s *settleSetup) { delete(s.bookings, "woocommerce:revolut_cc") }, paymentmethods.ErrNoAccount},
		"account not in the books": {func(s *settleSetup) {
			s.bookings["woocommerce:revolut_cc"] = &paymentmethods.Booking{AccountID: "fa-revolut"}
		}, paymentmethods.ErrAccountNotBooked},
		"amounts differ":       {func(s *settleSetup) { s.d.orders.order.TotalMinorUnits = orderGross + 4 }, invoices.ErrOrderPaymentDiffers},
		"not paid at checkout": {func(s *settleSetup) { s.d.orders.order.PaymentMethod = "cod" }, invoices.ErrOrderNotPaid},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := paidWebshopOrder()
			tc.edit(s)
			svc := s.service(t)
			draft, err := svc.FromOrderUnder(shopCtx(), "order-1", appinvoices.OrderTerms{})
			require.NoError(t, err)

			inv, unsettled, err := svc.IssueSettled(shopCtx(), draft.ID)

			require.NoError(t, err)
			assert.ErrorIs(t, unsettled, tc.why)
			assert.Equal(t, invoices.Issued, inv.Status)
			assert.Empty(t, inv.Payments)
			assert.Equal(t, "Pay "+inv.Number, inv.PaymentText, "it asks to be paid, as it is open")
			assert.Equal(t, "Pay "+inv.Number, s.d.repo.byID[inv.ID].PaymentText)
		})
	}
}

// The payment is recorded in the issue's own transaction: a payment that
// fails to save fails the issue, so no invoice says paid without it.
func TestIssueSettled_aPaymentThatFailsToSaveFailsTheIssue(t *testing.T) {
	s := paidWebshopOrder()
	s.d.repo.payErr = errors.New("connection reset")
	svc := s.service(t)
	draft, err := svc.FromOrderUnder(shopCtx(), "order-1", appinvoices.OrderTerms{})
	require.NoError(t, err)

	_, _, err = svc.IssueSettled(shopCtx(), draft.ID)
	assert.Error(t, err)

	_, err = svc.IssueByHand(shopCtx(), draft.ID)
	assert.Error(t, err, "by hand too, instead of only logging it")
}

func TestSettleFromOrder_errorsARuleReportsAsItsFailedStep(t *testing.T) {
	s := paidWebshopOrder()
	delete(s.bookings, "woocommerce:revolut_cc")
	svc := s.service(t)
	draft, err := svc.FromOrderUnder(shopCtx(), "order-1", appinvoices.OrderTerms{})
	require.NoError(t, err)
	_, _, err = svc.IssueSettled(shopCtx(), draft.ID)
	require.NoError(t, err)

	_, err = svc.SettleFromOrder(shopCtx(), draft.ID)
	assert.ErrorIs(t, err, paymentmethods.ErrNoAccount)

	s.bookings["woocommerce:revolut_cc"] = &paymentmethods.Booking{AccountID: "fa-revolut"}
	_, err = svc.SettleFromOrder(shopCtx(), draft.ID)
	assert.ErrorIs(t, err, paymentmethods.ErrAccountNotBooked)
}

// Deleting the payment of an invoice issued with the paid text switches it
// back to the text asking to be paid, in the same transaction, so its PDF
// no longer says it was paid.
func TestDeletePayment_anInvoiceIssuedPaidAsksToBePaidAgain(t *testing.T) {
	s := paidWebshopOrder()
	svc, inv := s.issuedByHand(t)
	require.Equal(t, "Paid "+inv.Number, inv.PaymentText)
	require.Len(t, inv.Payments, 1)

	got, err := svc.DeletePayment(shopCtx(), inv.ID, inv.Payments[0].ID)

	require.NoError(t, err)
	assert.Empty(t, got.Payments)
	assert.Equal(t, "Pay "+inv.Number, got.PaymentText)
	assert.Equal(t, "Pay "+inv.Number, s.d.repo.byID[inv.ID].PaymentText, "stored with it")
	e := lastEvent(t, s.d)
	assert.Equal(t, events.InvoicePaymentTextChanged.Subject, e.Subject)
	assert.Equal(t, map[string][2]any{"says_paid": {true, false}}, e.Changes())
	assert.Equal(t, events.InvoicePaymentDeleted.Subject, s.d.outbox.Events[len(s.d.outbox.Events)-2].Subject)
}

func TestDeletePayment_anInvoiceStillPaidKeepsThePaidText(t *testing.T) {
	s := paidWebshopOrder()
	svc, inv := s.issuedByHand(t)
	twice, err := svc.RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: orderGross, Note: "paid twice"})
	require.NoError(t, err)

	got, err := svc.DeletePayment(shopCtx(), inv.ID, twice.Payments[1].ID)

	require.NoError(t, err)
	assert.Equal(t, "Paid "+inv.Number, got.PaymentText, "nothing left to pay still")
	assert.Equal(t, events.InvoicePaymentDeleted.Subject, lastEvent(t, s.d).Subject)
}

func TestDeletePayment_anInvoiceAskingToBePaidKeepsItsText(t *testing.T) {
	s := paidWebshopOrder()
	delete(s.bookings, "woocommerce:revolut_cc")
	svc, inv := s.issuedByHand(t)
	require.Equal(t, "Pay "+inv.Number, inv.PaymentText)
	paid, err := svc.RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: orderGross - 100})
	require.NoError(t, err)
	require.Equal(t, "Pay "+inv.Number, paid.PaymentText, "paid in part: still asks")

	got, err := svc.DeletePayment(shopCtx(), inv.ID, paid.Payments[0].ID)

	require.NoError(t, err)
	assert.Equal(t, "Pay "+inv.Number, got.PaymentText)
	assert.Equal(t, events.InvoicePaymentDeleted.Subject, lastEvent(t, s.d).Subject)
}

// PaidAtCheckout: the customer paid the order at checkout but its payment
// is not on the invoice -- no account for the method, the account not in
// the books, amounts that differ, or simply not recorded yet. Such an
// invoice gets no payment reminders.
func TestPaidAtCheckout_anOrderPaidWithoutItsPaymentRecorded(t *testing.T) {
	cases := map[string]func(*settleSetup){
		"no account": func(s *settleSetup) { delete(s.bookings, "woocommerce:revolut_cc") },
		"not booked": func(s *settleSetup) {
			s.bookings["woocommerce:revolut_cc"] = &paymentmethods.Booking{AccountID: "fa-revolut"}
		},
		"amounts differ": func(s *settleSetup) { s.d.orders.order.TotalMinorUnits = orderGross + 4 },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			s := paidWebshopOrder()
			setup(s)
			svc, inv := s.issuedByHand(t)
			require.Empty(t, inv.Payments)

			paid, err := svc.PaidAtCheckout(shopCtx(), inv.ID)

			require.NoError(t, err)
			assert.True(t, paid)
		})
	}
}

func TestPaidAtCheckout_notWhenUnpaidOrRecorded(t *testing.T) {
	unpaid := paidWebshopOrder()
	unpaid.d.orders.order.Status, unpaid.d.orders.order.PaymentMethod, unpaid.d.orders.order.DatePaid = oms.SalesOrderStatusOnHold, "bacs", nil
	notAtCheckout := paidWebshopOrder()
	notAtCheckout.d.orders.order.PaymentMethod = "invoice_later"
	notAtCheckout.bookings["woocommerce:invoice_later"] = &paymentmethods.Booking{NotPaidAtCheckout: true}
	cases := map[string]*settleSetup{
		"unpaid order":         unpaid,
		"not paid at checkout": notAtCheckout,
		"payment recorded":     paidWebshopOrder(),
	}
	for name, s := range cases {
		t.Run(name, func(t *testing.T) {
			svc, inv := s.issuedByHand(t)

			paid, err := svc.PaidAtCheckout(shopCtx(), inv.ID)

			require.NoError(t, err)
			assert.False(t, paid)
		})
	}
}

// A bank match unlinked in banking deletes the payment through the use
// case, in banking's transaction (#173): the invoice issued with the paid
// text asks to be paid again, as when deleted on the invoice page.
func TestDeletePaymentInTx_anInvoiceIssuedPaidAsksToBePaidAgain(t *testing.T) {
	s := paidWebshopOrder()
	svc, inv := s.issuedByHand(t)
	require.Equal(t, "Paid "+inv.Number, inv.PaymentText)
	require.Len(t, inv.Payments, 1)

	require.NoError(t, svc.DeletePaymentInTx(shopCtx(), inv.ID, inv.Payments[0].ID))

	stored, err := s.d.repo.Get(shopCtx(), inv.ID)
	require.NoError(t, err)
	assert.Empty(t, stored.Payments)
	assert.Equal(t, "Pay "+inv.Number, stored.PaymentText)
	assert.Equal(t, events.InvoicePaymentDeleted.Subject, s.d.outbox.Events[len(s.d.outbox.Events)-2].Subject)
	assert.Equal(t, events.InvoicePaymentTextChanged.Subject, lastEvent(t, s.d).Subject)

	assert.ErrorIs(t, svc.DeletePaymentInTx(shopCtx(), inv.ID, "gone"), invoices.ErrPaymentNotFound)
}

// A payment banking made from a bank transaction is recorded through the
// use case, with its one event naming the transaction (#173).
func TestAddPaymentInTx_recordsABankPaymentWithItsEvent(t *testing.T) {
	s := paidWebshopOrder()
	delete(s.bookings, "woocommerce:revolut_cc")
	svc, inv := s.issuedByHand(t)
	require.Empty(t, inv.Payments)
	p, err := inv.NewPayment(today, orderGross, "", today)
	require.NoError(t, err)
	txID := "tx-1"
	p.BankTransactionID, p.BankLink = &txID, "manual"
	before := len(s.d.outbox.Events)

	require.NoError(t, svc.AddPaymentInTx(shopCtx(), &p))

	require.NotEmpty(t, p.ID)
	stored, err := s.d.repo.Get(shopCtx(), inv.ID)
	require.NoError(t, err)
	require.Len(t, stored.Payments, 1)
	assert.Equal(t, "tx-1", *stored.Payments[0].BankTransactionID)
	require.Len(t, s.d.outbox.Events, before+2, "the payment, then the text it now says paid with (#180)")
	e := s.d.outbox.Events[before]
	assert.Equal(t, events.InvoicePaymentRecorded.Subject, e.Subject)
	assert.Equal(t, "tx-1", e.Data()["bank_transaction_id"])
	assert.EqualValues(t, 0, e.Data()["balance_minor_units"])
}

// A payment recorded later that settles the invoice in full switches its
// text to the paid one, in the same transaction, with the change as an
// event (#180, the mirror of #145). The PDF is printed from the text.
func TestRecordPayment_settlingInFullSwitchesToThePaidText(t *testing.T) {
	s := paidWebshopOrder()
	delete(s.bookings, "woocommerce:revolut_cc")
	svc, inv := s.issuedByHand(t)
	require.Equal(t, "Pay "+inv.Number, inv.PaymentText)

	got, err := svc.RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: orderGross})

	require.NoError(t, err)
	assert.Equal(t, "Paid "+inv.Number, got.PaymentText)
	assert.Equal(t, "Paid "+inv.Number, s.d.repo.byID[inv.ID].PaymentText, "stored with it")
	e := lastEvent(t, s.d)
	assert.Equal(t, events.InvoicePaymentTextChanged.Subject, e.Subject)
	assert.Equal(t, map[string][2]any{"says_paid": {false, true}}, e.Changes())
	assert.Equal(t, events.InvoicePaymentRecorded.Subject, s.d.outbox.Events[len(s.d.outbox.Events)-2].Subject)

	// Deleting it again asks to be paid again (#145): the two mirror.
	got, err = svc.DeletePayment(shopCtx(), inv.ID, got.Payments[0].ID)
	require.NoError(t, err)
	assert.Equal(t, "Pay "+inv.Number, got.PaymentText)
}

func TestRecordPayment_aPartialPaymentChangesNothing(t *testing.T) {
	s := paidWebshopOrder()
	delete(s.bookings, "woocommerce:revolut_cc")
	svc, inv := s.issuedByHand(t)

	got, err := svc.RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: orderGross - 1})

	require.NoError(t, err)
	assert.Equal(t, "Pay "+inv.Number, got.PaymentText)
	assert.Equal(t, events.InvoicePaymentRecorded.Subject, lastEvent(t, s.d).Subject)

	// The rest settles it.
	got, err = svc.RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 1})
	require.NoError(t, err)
	assert.Equal(t, "Paid "+inv.Number, got.PaymentText)
}

// A bank match recorded through the use case settles in the same way.
func TestAddPaymentInTx_settlingInFullSwitchesToThePaidText(t *testing.T) {
	s := paidWebshopOrder()
	delete(s.bookings, "woocommerce:revolut_cc")
	svc, inv := s.issuedByHand(t)
	p, err := inv.NewPayment(today, orderGross, "", today)
	require.NoError(t, err)

	require.NoError(t, svc.AddPaymentInTx(shopCtx(), &p))

	assert.Equal(t, "Paid "+inv.Number, s.d.repo.byID[inv.ID].PaymentText)
	assert.Equal(t, events.InvoicePaymentTextChanged.Subject, lastEvent(t, s.d).Subject)
}

// An invoice issued paid keeps its text when paid twice over.
func TestRecordPayment_anInvoiceSayingPaidKeepsItsText(t *testing.T) {
	s := paidWebshopOrder()
	svc, inv := s.issuedByHand(t)
	require.Equal(t, "Paid "+inv.Number, inv.PaymentText)
	before := len(s.d.outbox.Events)

	_, err := svc.RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 100})

	require.NoError(t, err)
	assert.Len(t, s.d.outbox.Events, before+1, "only the payment")
}
