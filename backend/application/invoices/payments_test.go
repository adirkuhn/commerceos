package invoices_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
)

// issuedInvoice is an issued 30.25 invoice (2 x 12.50 at 21%) for cust-1.
func issuedInvoice(t *testing.T, d deps) *invoices.Invoice {
	t.Helper()
	svc := d.service(t)
	inv, err := svc.CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{
		{Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1250, VATCodeID: str("sales_high")},
	}})
	require.NoError(t, err)
	inv, err = d.service(t).Issue(shopCtx(), inv.ID)
	require.NoError(t, err)
	require.Equal(t, int64(3025), inv.Totals().Gross)
	return inv
}

func TestRecordPayment_PartThenFull(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)

	got, err := d.service(t).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 1000, Note: "first part"})
	require.NoError(t, err)
	assert.Equal(t, invoices.StateOpen, got.Settlement(today).State)
	assert.Equal(t, int64(2025), got.Settlement(today).Balance)

	got, err = d.service(t).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 2025})
	require.NoError(t, err)
	assert.Equal(t, invoices.StatePaid, got.Settlement(today).State)
	require.Len(t, got.Payments, 2)
	assert.Equal(t, "first part", got.Payments[0].Note)

	e := lastEvent(t, d)
	assert.Equal(t, events.InvoicePaymentRecorded.Subject, e.Subject)
	assert.Equal(t, got.Payments[1].ID, e.Payload["entity_id"])
	assert.Equal(t, map[string]any{"invoice_id": inv.ID, "amount_minor_units": float64(2025), "currency": "EUR", "paid_on": "2026-11-26", "balance_minor_units": float64(0)}, e.Data())
}

func TestRecordPayment_Refused(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)
	draft, err := d.service(t).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1")})
	require.NoError(t, err)

	_, err = d.service(t).RecordPayment(shopCtx(), draft.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 100})
	assert.ErrorIs(t, err, invoices.ErrNotIssued)
	_, err = d.service(t).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today.AddDate(0, 0, 1), AmountMinor: 100})
	assert.ErrorIs(t, err, invoices.ErrPaymentInFuture)
	_, err = d.service(t).RecordPayment(shopCtx(), "nope", appinvoices.PaymentInput{PaidOn: today, AmountMinor: 100})
	assert.ErrorIs(t, err, invoices.ErrNotFound)
	assert.Empty(t, d.repo.payments[inv.ID])
}

func TestDeletePayment(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)
	got, err := d.service(t).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 3025})
	require.NoError(t, err)

	got, err = d.service(t).DeletePayment(shopCtx(), inv.ID, got.Payments[0].ID)

	require.NoError(t, err)
	assert.Empty(t, got.Payments)
	assert.Equal(t, invoices.StateOpen, got.Settlement(today).State)
	e := lastEvent(t, d)
	assert.Equal(t, events.InvoicePaymentDeleted.Subject, e.Subject)
	assert.Equal(t, map[string]any{"invoice_id": inv.ID, "amount_minor_units": float64(3025), "balance_minor_units": float64(3025)}, e.Data())

	_, err = d.service(t).DeletePayment(shopCtx(), inv.ID, "pay-9")
	assert.ErrorIs(t, err, invoices.ErrPaymentNotFound)
}

func TestCreateCreditNote_DraftOfTheInvoiceNegated(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)

	note, err := d.service(t).CreateCreditNote(shopCtx(), inv.ID)

	require.NoError(t, err)
	assert.NotEmpty(t, note.ID)
	assert.Equal(t, invoices.Draft, note.Status)
	assert.Equal(t, inv.ID, *note.CreditsInvoiceID)
	assert.Equal(t, inv.Number, note.CreditsNumber)
	assert.Equal(t, int64(-3025), note.Totals().Gross)
	assert.Equal(t, today, note.CreatedAt)
	e := lastEvent(t, d)
	assert.Equal(t, events.InvoiceCreated.Subject, e.Subject)
	assert.Equal(t, inv.ID, e.Data()["credits_invoice_id"])
}

func TestCreateCreditNote_OfADraftIsRefused(t *testing.T) {
	d := newDeps()
	draft, err := d.service(t).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1")})
	require.NoError(t, err)

	_, err = d.service(t).CreateCreditNote(shopCtx(), draft.ID)

	assert.ErrorIs(t, err, invoices.ErrNotIssued)
}

func TestIssueCreditNote_InTheSameSeriesAndSettlesTheInvoice(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)
	note, err := d.service(t).CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)

	note, err = d.service(t).Issue(shopCtx(), note.ID)

	require.NoError(t, err)
	assert.Equal(t, "2026-0002", note.Number)
	got, err := d.service(t).Get(shopCtx(), inv.ID)
	require.NoError(t, err)
	assert.Equal(t, invoices.StatePaid, got.Settlement(today).State, "fully credited, nothing left to pay")

	_, err = d.service(t).CreateCreditNote(shopCtx(), inv.ID)
	assert.ErrorIs(t, err, invoices.ErrNothingToCredit)
}

func TestIssueCreditNote_MoreThanIsLeftTakesNoNumber(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)
	note, err := d.service(t).CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)
	_, err = d.service(t).UpdateDraft(shopCtx(), note.ID, appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{
		{Description: "Coffee beans", QuantityMilli: -3000, UnitPriceMinor: 1250, VATCodeID: str("sales_high")},
	}})
	require.NoError(t, err)

	_, err = d.service(t).Issue(shopCtx(), note.ID)

	assert.ErrorIs(t, err, invoices.ErrCreditExceedsInvoice)
	assert.Zero(t, d.repo.counter[standard(2027)])
	assert.Equal(t, 1, d.repo.counter[standard(2026)], "only the invoice took a number")
}

func TestUpdateCreditNote_KeepsTheCreditedCustomerAndCurrency(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)
	note, err := d.service(t).CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)

	note, err = d.service(t).UpdateDraft(shopCtx(), note.ID, appinvoices.DraftInput{
		BillTo: &invoices.BillTo{Name: "Someone else"}, Currency: "USD",
		Lines: []appinvoices.LineInput{{Description: "Part", QuantityMilli: -1000, UnitPriceMinor: 1250, VATCodeID: str("sales_high")}},
	})

	require.NoError(t, err)
	assert.Equal(t, "cust-1", *note.CustomerID)
	assert.Equal(t, "EUR", note.Currency)
	assert.Equal(t, inv.BillTo, note.BillTo, "a credit note is addressed as the invoice it credits")
	assert.Equal(t, inv.ID, *note.CreditsInvoiceID)
	assert.Equal(t, int64(-1250), note.Lines[0].Amount())
}

func TestList_ByPaymentState(t *testing.T) {
	d := newDeps()
	open := issuedInvoice(t, d)
	paidOne := issuedInvoice(t, d)
	_, err := d.service(t).RecordPayment(shopCtx(), paidOne.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 3025})
	require.NoError(t, err)
	_, err = d.service(t).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1")})
	require.NoError(t, err)

	list, total, err := d.service(t).List(shopCtx(), invoices.Filter{}, invoices.StatePaid)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, 1, total)
	assert.Equal(t, paidOne.ID, list[0].ID)
	assert.Equal(t, invoices.Filter{Status: invoices.Issued, WithoutCreditNotes: true}, d.repo.stateFilter)
	assert.Equal(t, [][]string{{paidOne.ID}}, d.repo.byIDs, "only the page is read in full")

	later := d.service(t).WithClock(func() time.Time { return today.AddDate(0, 2, 0) })
	list, _, err = later.List(shopCtx(), invoices.Filter{}, invoices.StateOverdue)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, open.ID, list[0].ID)

	list, _, err = d.service(t).List(shopCtx(), invoices.Filter{}, invoices.StateOverdue)
	require.NoError(t, err)
	assert.Empty(t, list, "not due yet")

	list, total, err = d.service(t).List(shopCtx(), invoices.Filter{}, invoices.StateNone)
	require.NoError(t, err)
	assert.Len(t, list, 3)
	assert.Equal(t, 3, total)
	assert.Equal(t, invoices.Filter{}, d.repo.lastFilter)
}

func TestList_PagesAStateInTheService(t *testing.T) {
	d := newDeps()
	for range 3 {
		inv := issuedInvoice(t, d)
		_, err := d.service(t).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 3025})
		require.NoError(t, err)
	}

	all, total, err := d.service(t).List(shopCtx(), invoices.Filter{}, invoices.StatePaid)
	require.NoError(t, err)
	require.Len(t, all, 3)
	assert.Equal(t, 3, total)

	page, total, err := d.service(t).List(shopCtx(), invoices.Filter{Page: 2, PerPage: 2}, invoices.StatePaid)
	require.NoError(t, err)
	assert.Equal(t, 3, total, "the count of every match, not of the page")
	require.Len(t, page, 1)
	assert.Equal(t, all[2].ID, page[0].ID)
	assert.Equal(t, invoices.Filter{Status: invoices.Issued, WithoutCreditNotes: true, Page: 2, PerPage: 2}, d.repo.stateFilter,
		"the store works the state out and pages")
	assert.Equal(t, []string{all[2].ID}, d.repo.byIDs[len(d.repo.byIDs)-1], "only the page is read in full")

	past, total, err := d.service(t).List(shopCtx(), invoices.Filter{Page: 3, PerPage: 2}, invoices.StatePaid)
	require.NoError(t, err)
	assert.Empty(t, past)
	assert.Equal(t, 3, total)
}

func TestList_AStateKeepsTheOtherFiltersAndAsksForIssuedInvoices(t *testing.T) {
	d := newDeps()
	ext := true

	_, _, err := d.service(t).List(shopCtx(), invoices.Filter{Status: invoices.Draft, CustomerID: "cust-1", Query: "2026",
		External: &ext, Unlimited: true, PerPage: 50}, invoices.StateOpen)

	require.NoError(t, err)
	assert.Equal(t, invoices.Filter{Status: invoices.Issued, WithoutCreditNotes: true, CustomerID: "cust-1", Query: "2026",
		External: &ext, PerPage: 50}, d.repo.stateFilter, "a state is of issued invoices, always one page")
	assert.Equal(t, today.Format(time.DateOnly), d.repo.stateToday.Format(time.DateOnly), "the shop's day")
}

func TestList_AStateFailsWithTheStore(t *testing.T) {
	d := newDeps()
	issuedInvoice(t, d)
	d.repo.stateErr = errors.New("db down")

	_, _, err := d.service(t).List(shopCtx(), invoices.Filter{}, invoices.StateOpen)
	assert.ErrorContains(t, err, "listInvoices: db down")

	d.repo.stateErr, d.repo.byIDsErr = nil, errors.New("lines gone")
	_, _, err = d.service(t).List(shopCtx(), invoices.Filter{}, invoices.StateOpen)
	assert.ErrorContains(t, err, "listInvoices: lines gone")
}

func lastEvent(t *testing.T, d deps) eventrecordtest.Event {
	t.Helper()
	require.NotEmpty(t, d.outbox.Events)
	return d.outbox.Events[len(d.outbox.Events)-1]
}

func TestSetLayout_alsoOnAnIssuedInvoice(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)
	layout := "l-2"

	got, err := d.service(t).SetLayout(shopCtx(), inv.ID, &layout)

	require.NoError(t, err)
	assert.Equal(t, &layout, got.LayoutID)
	assert.Equal(t, inv.Number, got.Number, "nothing else changes")
	assert.Equal(t, inv.Totals(), got.Totals())
	e := lastEvent(t, d)
	assert.Equal(t, "invoices.invoice.layout_changed", e.Subject)
	assert.Equal(t, map[string][2]any{"layout_id": {nil, "l-2"}}, e.Changes())

	_, err = d.service(t).SetLayout(shopCtx(), "nope", nil)
	assert.ErrorIs(t, err, invoices.ErrNotFound)
}

func TestRecordPayment_TodayIsTheShopsDay(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)
	// 23:30 UTC is already the next day in Amsterdam.
	late := time.Date(today.Year(), today.Month(), today.Day(), 23, 30, 0, 0, time.UTC)
	shop := dutchShop()
	shop.s.Timezone = "Europe/Amsterdam"
	svc := func() *appinvoices.Service {
		return appinvoices.NewService(newMockGormDB(t), d.repo, d.customers, d.orders, dutchCodes(), shop, d.outbox).
			WithClock(func() time.Time { return late })
	}

	_, err := svc().RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today.AddDate(0, 0, 2), AmountMinor: 100})
	assert.ErrorIs(t, err, invoices.ErrPaymentInFuture)

	_, err = svc().RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today.AddDate(0, 0, 1), AmountMinor: 100})
	require.NoError(t, err, "the shop's today is accepted")
}

func TestRecordPayment_paidElsewhereKeepsItsAccount(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)
	got, err := d.service(t).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 3025, LedgerAccountID: str("acc-loan")})
	require.NoError(t, err)
	assert.Equal(t, str("acc-loan"), got.Payments[0].LedgerAccountID)
}

func TestBookPaymentOn_aWaitingPaymentGoesOnTheAccount(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)
	got, err := d.service(t).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 3025})
	require.NoError(t, err)
	pay := got.Payments[0].ID

	require.NoError(t, d.service(t).BookPaymentOn(shopCtx(), inv.ID, pay, "acc-loan"))
	assert.Equal(t, str("acc-loan"), d.repo.payments[inv.ID][0].LedgerAccountID)
	e := lastEvent(t, d)
	assert.Equal(t, events.InvoicePaymentBooked.Subject, e.Subject)
	assert.Equal(t, pay, e.Payload["entity_id"])
	assert.Equal(t, map[string]any{"invoice_id": inv.ID, "ledger_account_id": "acc-loan"}, e.Data())

	err = d.service(t).BookPaymentOn(shopCtx(), inv.ID, pay, "acc-other")
	assert.ErrorIs(t, err, invoices.ErrPaymentBooked, "booked once")
	err = d.service(t).BookPaymentOn(shopCtx(), inv.ID, "nope", "acc-loan")
	assert.ErrorIs(t, err, invoices.ErrPaymentNotFound)
}

// payRefs keeps refs in memory (external_refs).
type payRefs struct{ refs []dedupe.Ref }

func (p *payRefs) Lookup(_ context.Context, entity, source, conn string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, r := range p.refs {
		for _, id := range ids {
			if r.Entity == entity && r.Source == source && r.ConnectionID == conn && r.ExternalID == id {
				out[id] = r.EntityID
			}
		}
	}
	return out, nil
}

func (p *payRefs) Add(_ context.Context, refs []dedupe.Ref) error {
	p.refs = append(p.refs, refs...)
	return nil
}

func (p *payRefs) RefsOf(_ context.Context, entity string, ids []string) (map[string][]dedupe.Ref, error) {
	out := map[string][]dedupe.Ref{}
	for _, r := range p.refs {
		for _, id := range ids {
			if r.Entity == entity && r.EntityID == id {
				out[id] = append(out[id], r)
			}
		}
	}
	return out, nil
}

func TestRecordPayment_aSourcesPaymentIsRecordedOnce(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)
	refs := &payRefs{}
	_, err := d.service(t).WithPaymentRefs(refs).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today.AddDate(0, 0, -1), AmountMinor: 3025})
	require.NoError(t, err)

	order := &dedupe.Ref{Source: paydedupe.SourceOrder, ExternalID: "order-1"}
	got, err := d.service(t).WithPaymentRefs(refs).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 3025, Source: order})
	require.NoError(t, err)
	require.Len(t, got.Payments, 1, "the payment typed in is the order's: linked, not recorded twice")
	assert.Equal(t, events.InvoicePaymentSourceLinked.Subject, lastEvent(t, d).Subject)
	require.Len(t, refs.refs, 1)
	assert.Equal(t, got.Payments[0].ID, refs.refs[0].EntityID)

	got, err = d.service(t).WithPaymentRefs(refs).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 3025, Source: order})
	require.NoError(t, err)
	assert.Len(t, got.Payments, 1, "the order's payment again: found by its id")
}

func TestRecordPayment_aSourcesNewPaymentKeepsItsID(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)
	refs := &payRefs{}
	imp := &dedupe.Ref{Source: paydedupe.SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "p-1"}
	got, err := d.service(t).WithPaymentRefs(refs).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 1000, Source: imp})
	require.NoError(t, err)
	require.Len(t, got.Payments, 1)
	require.Len(t, refs.refs, 1)
	assert.Equal(t, dedupe.Ref{Entity: paydedupe.InvoiceEntity, EntityID: got.Payments[0].ID, Source: paydedupe.SourceBookkeepingImport,
		ConnectionID: "adm", ExternalID: "p-1"}, refs.refs[0])

	// A second part payment of the import, equal to the first, is its own.
	got, err = d.service(t).WithPaymentRefs(refs).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 1000,
		Source: &dedupe.Ref{Source: paydedupe.SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "p-2"}})
	require.NoError(t, err)
	assert.Len(t, got.Payments, 2)
}

// Banking books a payment that waited for its bank transaction through
// the use case, in its own transaction (#224, as #173 for adding one):
// one invoices.payment.booked naming the transaction, the payload it had
// when banking recorded it.
func TestBookPaymentInTx_booksAWaitingPaymentOnItsBankTransaction(t *testing.T) {
	d := newDeps()
	inv := issuedInvoice(t, d)
	got, err := d.service(t).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 3025})
	require.NoError(t, err)
	p := got.Payments[0]
	txID := "tx-1"
	p.BankTransactionID, p.BankLink = &txID, "auto"
	before := len(d.outbox.Events)

	require.NoError(t, d.service(t).BookPaymentInTx(shopCtx(), p))

	stored := d.repo.payments[inv.ID][0]
	assert.Equal(t, str("tx-1"), stored.BankTransactionID)
	assert.Equal(t, "auto", stored.BankLink)
	require.Len(t, d.outbox.Events, before+1, "one event")
	e := lastEvent(t, d)
	assert.Equal(t, events.InvoicePaymentBooked.Subject, e.Subject)
	assert.Equal(t, p.ID, e.Payload["entity_id"])
	assert.Equal(t, map[string]any{"invoice_id": inv.ID, "bank_transaction_id": "tx-1"}, e.Data())

	p.ID = "nope"
	assert.ErrorIs(t, d.service(t).BookPaymentInTx(shopCtx(), p), invoices.ErrPaymentNotFound)
}
