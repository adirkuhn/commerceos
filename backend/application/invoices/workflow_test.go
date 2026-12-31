package invoices_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

type stubWorkflows []workflows.Workflow

func (s stubWorkflows) List(context.Context) ([]workflows.Workflow, error) { return s, nil }

var shopWorkflows = stubWorkflows{
	{ID: "wf-standard", Name: "Standard", PaymentTermDays: 21, NumberFormat: workflows.StandardNumberFormat, IsDefault: true},
	{ID: "wf-trade", Name: "Trade", PaymentTermDays: 60, NumberFormat: "T{year}/{number:3}"},
	{ID: "wf-shop", Name: "Shop", PaymentTermDays: 0, NumberFormat: "S{number}"},
}

func (d deps) withWorkflows(t *testing.T) *appinvoices.Service {
	return d.service(t).WithWorkflows(shopWorkflows)
}

func TestCreateDraft_TermFromTheDefaultWorkflow(t *testing.T) {
	d := newDeps()

	inv, err := d.withWorkflows(t).CreateDraft(shopCtx(), appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Walk-in"}})

	require.NoError(t, err)
	assert.Nil(t, inv.WorkflowID, "the default, not pinned")
	assert.Equal(t, 21, inv.PaymentTermDays)
}

func TestCreateDraft_ChosenWorkflow(t *testing.T) {
	d := newDeps()

	inv, err := d.withWorkflows(t).CreateDraft(shopCtx(), appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Walk-in"}, WorkflowID: str("wf-trade")})

	require.NoError(t, err)
	assert.Equal(t, str("wf-trade"), inv.WorkflowID)
}

func TestCreateDraft_CustomersWorkflowButTheirOwnTerm(t *testing.T) {
	d := newDeps()
	c := d.customers["cust-1"]
	c.Invoicing.WorkflowID = str("wf-trade")
	d.customers["cust-1"] = c

	inv, err := d.withWorkflows(t).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1")})
	require.NoError(t, err)
	assert.Equal(t, str("wf-trade"), inv.WorkflowID, "the customer's workflow")
	assert.Equal(t, 30, inv.PaymentTermDays, "the customer's own term still wins")

	c.Invoicing.PaymentTermDays = nil
	d.customers["cust-1"] = c
	inv, err = d.withWorkflows(t).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1")})
	require.NoError(t, err)
	assert.Equal(t, 60, inv.PaymentTermDays, "else the workflow's")
}

func TestCreateDraft_UnknownWorkflow(t *testing.T) {
	d := newDeps()

	_, err := d.withWorkflows(t).CreateDraft(shopCtx(), appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Walk-in"}, WorkflowID: str("wf-other-shop")})

	assert.ErrorIs(t, err, workflows.ErrNotFound)
	assert.Empty(t, d.repo.byID)
}

func TestUpdateDraft_RecordsTheWorkflowChange(t *testing.T) {
	d := newDeps()
	inv, err := d.withWorkflows(t).CreateDraft(shopCtx(), appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Walk-in"}})
	require.NoError(t, err)

	_, err = d.withWorkflows(t).UpdateDraft(shopCtx(), inv.ID, appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Walk-in"}, WorkflowID: str("wf-trade")})

	require.NoError(t, err)
	last := d.outbox.Events[len(d.outbox.Events)-1]
	assert.Equal(t, [2]any{nil, "wf-trade"}, last.Changes()["workflow_id"])
	assert.Equal(t, [2]any{float64(21), float64(60)}, last.Changes()["payment_term_days"])
}

// fixedTexts fills a payment text in as "Pay <number>", or "Paid
// <number>" for an invoice with nothing left to pay.
type fixedTexts struct{ asked int }

func (f *fixedTexts) PaymentText(_ context.Context, inv invoices.Invoice, paid bool) (string, error) {
	f.asked++
	if paid {
		return "Paid " + inv.Number, nil
	}
	return "Pay " + inv.Number, nil
}

// SaysPaid: the invoice keeps the paid text.
func (f *fixedTexts) SaysPaid(_ context.Context, inv invoices.Invoice) (bool, error) {
	return inv.Status == invoices.Issued && inv.PaymentText == "Paid "+inv.Number, nil
}

// manyWorkflows is a service with the shop's workflows for several use
// cases in a row.
func (d deps) manyWorkflows(t *testing.T) *appinvoices.Service {
	return recurringService(t, d, &memRecurring{byID: map[string]invoices.Recurring{}}, today).WithWorkflows(shopWorkflows)
}

func issueIn(t *testing.T, svc *appinvoices.Service, workflowID *string) *invoices.Invoice {
	t.Helper()
	inv, err := svc.CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), WorkflowID: workflowID, Lines: []appinvoices.LineInput{coffee()}})
	require.NoError(t, err)
	inv, err = svc.Issue(shopCtx(), inv.ID)
	require.NoError(t, err)
	return inv
}

func TestIssue_NumberedInItsWorkflowsSeries(t *testing.T) {
	d := newDeps()
	svc := d.manyWorkflows(t)

	assert.Equal(t, "T2026/001", issueIn(t, svc, str("wf-trade")).Number)
	assert.Equal(t, "2026-0001", issueIn(t, svc, nil).Number, "the default workflow's own series")
	assert.Equal(t, "T2026/002", issueIn(t, svc, str("wf-trade")).Number)
	assert.Equal(t, "S1", issueIn(t, svc, str("wf-shop")).Number)
	assert.Equal(t, 1, d.repo.counter[series("S{number}", 0)], "a series without a year runs on across years")
}

func TestIssue_CreditNoteInTheOriginalsSeries(t *testing.T) {
	d := newDeps()
	svc := d.manyWorkflows(t)
	inv := issueIn(t, svc, str("wf-trade"))
	note, err := svc.CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)
	stored := d.repo.byID[note.ID]
	stored.WorkflowID = nil // even if the draft was moved to another workflow
	d.repo.byID[note.ID] = stored

	note, err = svc.Issue(shopCtx(), note.ID)

	require.NoError(t, err)
	assert.Equal(t, "T2026/002", note.Number)
}

func TestIssue_KeepsThePaymentTextAsIssued(t *testing.T) {
	d := newDeps()
	texts := &fixedTexts{}
	svc := d.manyWorkflows(t).WithPaymentTexts(texts)

	inv := issueIn(t, svc, str("wf-trade"))

	assert.Equal(t, "Pay T2026/001", inv.PaymentText, "filled in with the number it got")
	assert.Equal(t, "Pay T2026/001", d.repo.byID[inv.ID].PaymentText, "stored with it")

	note, err := svc.CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)
	note, err = svc.Issue(shopCtx(), note.ID)
	require.NoError(t, err)
	assert.Empty(t, note.PaymentText, "a credit note asks for no payment")
	assert.Equal(t, 1, texts.asked)
}

func TestIssue_NothingToPayKeepsThePaidPaymentText(t *testing.T) {
	d := newDeps()
	svc := d.manyWorkflows(t).WithPaymentTexts(&fixedTexts{})
	free := coffee()
	free.UnitPriceMinor = 0
	inv, err := svc.CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{free}})
	require.NoError(t, err)

	inv, err = svc.Issue(shopCtx(), inv.ID)

	require.NoError(t, err)
	assert.Equal(t, "Paid 2026-0001", inv.PaymentText)
}

func TestMakeRecurring_NumberedInItsWorkflowsSeries(t *testing.T) {
	d, rec := newDeps(), &memRecurring{byID: map[string]invoices.Recurring{}}
	texts := &fixedTexts{}
	in := monthly()
	in.WorkflowID = str("wf-trade")
	r, err := recurringService(t, d, rec, today).WithWorkflows(shopWorkflows).CreateRecurring(shopCtx(), in)
	require.NoError(t, err)

	made, _, err := recurringService(t, d, rec, today.AddDate(0, 0, 2)).WithWorkflows(shopWorkflows).WithPaymentTexts(texts).
		MakeRecurring(shopCtx(), r.ID)

	require.NoError(t, err)
	require.Len(t, made, 1)
	assert.Equal(t, "T2026/001", made[0].Number)
	assert.Equal(t, "Pay T2026/001", made[0].PaymentText)
}

func TestPreview_aDraftAsTypedNotSaved(t *testing.T) {
	d := newDeps()
	c := d.customers["cust-1"]
	c.Invoicing.WorkflowID = str("wf-trade")
	d.customers["cust-1"] = c

	inv, err := d.withWorkflows(t).Preview(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{coffee()}})

	require.NoError(t, err)
	assert.Equal(t, invoices.Draft, inv.Status)
	assert.Equal(t, str("wf-trade"), inv.WorkflowID, "the customer's workflow, as a saved draft would")
	assert.Len(t, inv.Lines, 1)
	assert.Empty(t, d.repo.byID, "nothing saved")
	assert.Empty(t, d.outbox.Events, "nothing recorded")
}

func TestFromOrderUnder_TheRulesWorkflow(t *testing.T) {
	d := orderDeps()
	wf := "wf-trade"

	inv, err := d.service(t).WithWorkflows(shopWorkflows).FromOrderUnder(shopCtx(), "order-1", appinvoices.OrderTerms{WorkflowID: &wf})

	require.NoError(t, err)
	assert.Equal(t, "wf-trade", *inv.WorkflowID)
}

// A sale at the till has no customer and no billing name: a rule's
// invoice is addressed to the shop's name for such sales, so it can be
// issued.
func TestFromOrderUnder_AWalkInSaleIsAddressedToTheShopsName(t *testing.T) {
	d := orderDeps()
	d.orders.order.CustomerID = nil

	inv, err := d.service(t).FromOrderUnder(shopCtx(), "order-1", appinvoices.OrderTerms{WalkIn: true, WalkInName: "Kassaverkoop"})

	require.NoError(t, err)
	assert.Equal(t, invoices.BillTo{Name: "Kassaverkoop"}, inv.BillTo)
}

func TestFromOrderUnder_AWalkInSaleWithoutAShopNameGetsTheStandardOneInItsLanguage(t *testing.T) {
	d := orderDeps()
	d.orders.order.CustomerID = nil

	inv, err := d.service(t).FromOrderUnder(shopCtx(), "order-1", appinvoices.OrderTerms{WalkIn: true})

	require.NoError(t, err)
	assert.Equal(t, "nl", inv.Language, "the shop's language")
	assert.Equal(t, "Particulier", inv.BillTo.Name)
}

func TestFromOrderUnder_AnOrderWithABillingNameKeepsIt(t *testing.T) {
	d := orderDeps()
	d.orders.order.CustomerID = nil
	d.orders.order.Billing = oms.Address{FirstName: "Jan", LastName: "Voorbeeld", City: "Utrecht"}

	inv, err := d.service(t).FromOrderUnder(shopCtx(), "order-1", appinvoices.OrderTerms{WalkIn: true, WalkInName: "Kassaverkoop"})

	require.NoError(t, err)
	assert.Equal(t, "Jan Voorbeeld", inv.BillTo.Name)
	assert.Equal(t, "Utrecht", inv.BillTo.City)
}

func TestFromOrder_ByHandAWalkInSaleIsLeftForTheShopToAddress(t *testing.T) {
	d := orderDeps()
	d.orders.order.CustomerID = nil

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Empty(t, inv.BillTo.Name)
}

func TestSetWorkflow_anIssuedInvoiceFollowsAnotherFromNowOn(t *testing.T) {
	d := newDeps()
	svc := d.manyWorkflows(t)
	inv := issueIn(t, svc, str("wf-trade"))
	stored := d.repo.byID[inv.ID]
	stored.PaymentText = "Pay T2026/001"
	d.repo.byID[inv.ID] = stored

	got, err := svc.SetWorkflow(shopCtx(), inv.ID, str("wf-shop"))

	require.NoError(t, err)
	assert.Equal(t, str("wf-shop"), got.WorkflowID)
	assert.Equal(t, "T2026/001", got.Number, "the number stays as issued")
	assert.Equal(t, inv.IssueDate, got.IssueDate)
	assert.Equal(t, inv.DueDate, got.DueDate, "the due date too")
	assert.Equal(t, inv.PaymentTermDays, got.PaymentTermDays, "and the term")
	assert.Equal(t, "Pay T2026/001", got.PaymentText, "and the text on the invoice")
	assert.Equal(t, inv.Totals(), got.Totals())
	assert.Equal(t, str("wf-shop"), d.repo.byID[inv.ID].WorkflowID, "stored")
	e := lastEvent(t, d)
	assert.Equal(t, "invoices.invoice.workflow_changed", e.Subject)
	assert.Equal(t, map[string][2]any{"workflow_id": {"wf-trade", "wf-shop"}}, e.Changes())

	got, err = svc.SetWorkflow(shopCtx(), inv.ID, nil)
	require.NoError(t, err)
	assert.Nil(t, got.WorkflowID, "back to the shop's default")
}

// workflowTexts fills a payment text in from the invoice's workflow, as
// the PDF does for an invoice issued before its text was kept.
type workflowTexts struct{ fixedTexts }

func (f *workflowTexts) PaymentText(_ context.Context, inv invoices.Invoice, paid bool) (string, error) {
	f.asked++
	w := "default"
	if inv.WorkflowID != nil {
		w = *inv.WorkflowID
	}
	return fmt.Sprintf("Pay %s (%s, paid %t)", inv.Number, w, paid), nil
}

func TestSetWorkflow_anInvoiceIssuedWithoutItsTextKeepsTheTextItShowed(t *testing.T) {
	d := newDeps()
	texts := &workflowTexts{}
	svc := d.manyWorkflows(t).WithPaymentTexts(texts)
	inv := issueIn(t, svc, str("wf-trade"))
	stored := d.repo.byID[inv.ID]
	stored.PaymentText = "" // issued before payment texts were kept
	d.repo.byID[inv.ID] = stored

	got, err := svc.SetWorkflow(shopCtx(), inv.ID, str("wf-shop"))

	require.NoError(t, err)
	assert.Equal(t, "Pay T2026/001 (wf-trade, paid false)", got.PaymentText, "the text it showed under its old workflow")
	assert.Equal(t, "Pay T2026/001 (wf-trade, paid false)", d.repo.byID[inv.ID].PaymentText, "stored")
	assert.Equal(t, map[string][2]any{"workflow_id": {"wf-trade", "wf-shop"}, "payment_text_kept": {false, true}}, lastEvent(t, d).Changes())

	asked := texts.asked
	_, err = svc.SetWorkflow(shopCtx(), inv.ID, nil)
	require.NoError(t, err)
	assert.Equal(t, "Pay T2026/001 (wf-trade, paid false)", d.repo.byID[inv.ID].PaymentText, "kept as it was")
	assert.Equal(t, asked, texts.asked, "a kept text is not filled in again")
	assert.NotContains(t, lastEvent(t, d).Changes(), "payment_text_kept")
}

func TestSetWorkflow_aCreditNoteKeepsNoPaymentText(t *testing.T) {
	d := newDeps()
	svc := d.manyWorkflows(t).WithPaymentTexts(&workflowTexts{})
	inv := issueIn(t, svc, str("wf-trade"))
	note, err := svc.CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)
	note, err = svc.Issue(shopCtx(), note.ID)
	require.NoError(t, err)

	got, err := svc.SetWorkflow(shopCtx(), note.ID, str("wf-shop"))

	require.NoError(t, err)
	assert.Empty(t, got.PaymentText, "a credit note asks for no payment")
}

func TestSetWorkflow_theSenderFollowsTheNewWorkflow(t *testing.T) {
	d := newDeps()
	sender := "si-trade"
	flows := stubWorkflows{shopWorkflows[0], shopWorkflows[1], shopWorkflows[2]}
	flows[1].SenderIdentityID = &sender
	svc := recurringService(t, d, &memRecurring{byID: map[string]invoices.Recurring{}}, today).WithWorkflows(flows)
	inv := issueIn(t, svc, str("wf-trade"))
	require.Equal(t, &sender, inv.SenderIdentityID, "issued as the trade workflow's sender")

	got, err := svc.SetWorkflow(shopCtx(), inv.ID, str("wf-shop"))

	require.NoError(t, err)
	assert.Nil(t, got.SenderIdentityID, "the shop workflow goes out as the company")
	assert.Equal(t, map[string][2]any{"workflow_id": {"wf-trade", "wf-shop"}, "sender_identity_id": {"si-trade", nil}}, lastEvent(t, d).Changes())
}

func TestSetWorkflow_toTheSameWorkflowChangesNothing(t *testing.T) {
	d := newDeps()
	svc := d.manyWorkflows(t)
	inv := issueIn(t, svc, str("wf-trade"))
	events := len(d.outbox.Events)
	updated := d.repo.byID[inv.ID].UpdatedAt

	got, err := svc.SetWorkflow(shopCtx(), inv.ID, str("wf-trade"))

	require.NoError(t, err)
	assert.Equal(t, str("wf-trade"), got.WorkflowID)
	assert.Len(t, d.outbox.Events, events, "no invoices.invoice.workflow_changed without a change")
	assert.Equal(t, updated, d.repo.byID[inv.ID].UpdatedAt, "not saved again")
}

func TestSetWorkflow_aCreditNoteToo(t *testing.T) {
	d := newDeps()
	svc := d.manyWorkflows(t)
	inv := issueIn(t, svc, str("wf-trade"))
	note, err := svc.CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)
	note, err = svc.Issue(shopCtx(), note.ID)
	require.NoError(t, err)

	got, err := svc.SetWorkflow(shopCtx(), note.ID, str("wf-shop"))

	require.NoError(t, err)
	assert.Equal(t, str("wf-shop"), got.WorkflowID)
	assert.Equal(t, note.Number, got.Number)
}

func TestSetWorkflow_refused(t *testing.T) {
	d := newDeps()
	svc := d.manyWorkflows(t)
	inv := issueIn(t, svc, str("wf-trade"))
	draft, err := svc.CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{coffee()}})
	require.NoError(t, err)

	_, err = svc.SetWorkflow(shopCtx(), inv.ID, str("wf-gone"))
	assert.ErrorIs(t, err, workflows.ErrNotFound)
	_, err = svc.SetWorkflow(shopCtx(), draft.ID, str("wf-shop"))
	assert.ErrorIs(t, err, invoices.ErrNotIssued, "a draft changes it in the editor, with its term")
	_, err = svc.SetWorkflow(shopCtx(), "nope", nil)
	assert.ErrorIs(t, err, invoices.ErrNotFound)
	assert.Equal(t, str("wf-trade"), d.repo.byID[inv.ID].WorkflowID, "unchanged")
}

// retexts records how the planned emails were rewritten.
type retexts struct {
	invoices.SendRepository
	calls [][3]any
}

func (r *retexts) RetextWaiting(_ context.Context, invoiceID string, from, to invoices.EmailText) error {
	r.calls = append(r.calls, [3]any{invoiceID, from, to})
	return nil
}

func TestSetWorkflow_plannedEmailsInTheOldWorkflowsWordsTakeTheNewOnes(t *testing.T) {
	d := newDeps()
	flows := stubWorkflows{shopWorkflows[0], shopWorkflows[1], shopWorkflows[2]}
	flows[1].EmailSubjects = map[string]string{"en": "Trade {invoice_number}"}
	flows[1].PaidEmailBodies = map[string]string{"en": "Trade, paid."}
	flows[2].EmailBodies = map[string]string{"en": "Shop, please pay."}
	sends := &retexts{}
	svc := recurringService(t, d, &memRecurring{byID: map[string]invoices.Recurring{}}, today).WithWorkflows(flows).WithSends(sends)
	inv := issueIn(t, svc, str("wf-trade"))
	lang := d.repo.byID[inv.ID].Language

	_, err := svc.SetWorkflow(shopCtx(), inv.ID, str("wf-shop"))

	require.NoError(t, err)
	text := func(w workflows.Workflow, paid bool) invoices.EmailText {
		subject, body := w.EmailFor(lang, paid)
		return invoices.EmailText{Subject: subject, Body: body}
	}
	assert.Equal(t, [][3]any{
		{inv.ID, text(flows[1], false), text(flows[2], false)},
		{inv.ID, text(flows[1], true), text(flows[2], true)},
	}, sends.calls, "what the shop typed itself stays as it is: only the old workflow's own words are swapped")
	assert.Equal(t, "Shop, please pay.", text(flows[2], false).Body)
}

// emailTexts writes the email an invoice offers in a workflow: its
// template's (here "template", paid or not) unless the workflow has its
// own subject.
type emailTexts struct{}

func (emailTexts) InvoiceEmailText(_ context.Context, _ invoices.Invoice, w workflows.Workflow, paid bool) (invoices.EmailText, error) {
	if s := w.EmailSubjects["en"]; s != "" && !paid {
		return invoices.EmailText{Subject: s, Body: "own"}, nil
	}
	return invoices.EmailText{Subject: fmt.Sprintf("template paid=%v", paid), Body: "template"}, nil
}

// #409: the planned emails go with the Message Center template; moving
// the invoice to a workflow with its own text swaps them, and between two
// workflows that both send the template nothing changes.
func TestSetWorkflow_plannedEmailsInTheTemplatesWordsTakeTheNewWorkflowsOwn(t *testing.T) {
	d := newDeps()
	flows := stubWorkflows{shopWorkflows[0], shopWorkflows[1], shopWorkflows[2]}
	flows[2].EmailSubjects = map[string]string{"en": "Shop {invoice_number}"}
	sends := &retexts{}
	svc := recurringService(t, d, &memRecurring{byID: map[string]invoices.Recurring{}}, today).WithWorkflows(flows).WithSends(sends).
		WithEmailTexts(emailTexts{})
	inv := issueIn(t, svc, str("wf-trade"))

	_, err := svc.SetWorkflow(shopCtx(), inv.ID, str("wf-shop"))

	require.NoError(t, err)
	assert.Equal(t, [][3]any{
		{inv.ID, invoices.EmailText{Subject: "template paid=false", Body: "template"}, invoices.EmailText{Subject: "Shop {invoice_number}", Body: "own"}},
	}, sends.calls, "paid, both send the template: unchanged")
}

// finishes takes how a send ended.
type finishes struct{ invoices.SendRepository }

func (finishes) Update(context.Context, *invoices.Send) error { return nil }

func TestFinishSend_aFailedEmailIsAnnouncedWithoutItsError(t *testing.T) {
	d := newDeps()
	svc := d.manyWorkflows(t).WithSends(finishes{})
	inv := issueIn(t, svc, str("wf-trade"))
	snd, err := invoices.NewSend(inv.ID, invoices.SendRequest{Method: invoices.SendEmail, Recipients: []string{"billing@example.com"}, Subject: "Invoice"}, "user-1", today)
	require.NoError(t, err)
	snd.MarkFailed(today, errors.New("550 billing@example.com: mailbox unavailable"))

	require.NoError(t, svc.FinishSend(shopCtx(), snd))

	e := lastEvent(t, d)
	assert.Equal(t, "invoices.invoice.send_failed", e.Subject)
	assert.Equal(t, map[string]any{"number": "T2026/001", "planned": false}, e.Data(), "not to whom, nor the mail server's words")
}
