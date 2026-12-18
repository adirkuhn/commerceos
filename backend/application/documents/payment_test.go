package documents_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

type stubWorkflows []workflows.Workflow

func (s stubWorkflows) Stored(context.Context) ([]workflows.Workflow, error) { return s, nil }

// stubNumbers: each series has given n numbers so far.
type stubNumbers map[string]int

func (s stubNumbers) PeekNumber(_ context.Context, format string, year int) (int, error) {
	return s[fmt.Sprintf("%s/%d", format, year)] + 1, nil
}

func withWorkflows(t *testing.T, list stubWorkflows, invs stubInvoices) fixture {
	return setup(t, func(d *appdocuments.Deps) {
		d.Workflows, d.Invoices, d.Numbers = list, invs, stubNumbers{"{year}-{number:4}/2026": 6, "T{number}/0": 41}
	})
}

var trade = workflows.Workflow{ID: "wf-trade", Name: "Trade", PaymentTermDays: 30,
	PaymentTexts: map[string]string{"nl": "Betaal {amount} voor {due_date} met kenmerk {payment_reference}."}}

func TestInvoicePDF_printsItsWorkflowsPaymentText(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	due := day.AddDate(0, 0, 30)
	inv := &invoices.Invoice{ID: "inv-9", Number: "2026-0009", Status: invoices.Issued, Language: "nl", IssueDate: &day, DueDate: &due,
		Currency: "EUR", WorkflowID: &trade.ID, BillTo: invoices.BillTo{Name: "Jan Voorbeeld"},
		Lines: []invoices.Line{{Description: "Koffie", QuantityMilli: 1000, UnitPriceMinor: 1000, VATRateBasisPoints: 2100}}}
	f := withWorkflows(t, stubWorkflows{{ID: "wf-std", Name: "Standard", IsDefault: true}, trade}, stubInvoices{"inv-9": inv})

	_, err := f.svc.InvoicePDF(context.Background(), "inv-9")

	require.NoError(t, err)
	assert.Equal(t, "Betaal € 12,10 voor 27-12-2026 met kenmerk RF09 2026 0009.", f.r.doc.PaymentText)
}

func TestInvoicePayment(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	draft := &invoices.Invoice{ID: "inv-d", Status: invoices.Draft, Language: "en", IssueDate: &day, PaymentTermDays: 14, Currency: "EUR",
		BillTo: invoices.BillTo{Name: "Jan Voorbeeld"}}
	note := &invoices.Invoice{ID: "inv-c", Status: invoices.Issued, Number: "2026-0010", CreditsInvoiceID: &draft.ID, Language: "en", Currency: "EUR"}
	f := withWorkflows(t, nil, stubInvoices{"inv-d": draft, "inv-c": note, "ext-1": {ID: "ext-1", External: true}})

	got, err := f.svc.InvoicePayment(context.Background(), "inv-d")
	require.NoError(t, err)
	assert.Equal(t, "Please pay €0.00 by 11-12-2026 to NL91ABNA0417164300 (Example Shop B.V.), mentioning RF63 2026 0007.", got.Text,
		"a draft: the standard text, due as if issued on its date, with the number its series gives next")
	assert.Equal(t, "RF6320260007", got.Reference)
	assert.True(t, got.Provisional, "final once issued")
	assert.Equal(t, "Standard", got.Workflow.Name)
	assert.Empty(t, got.Workflow.ID)
	assert.Equal(t, "en", got.Language)
	assert.Equal(t, workflows.StandardPaymentText("en"), got.Template, "the text as typed, values in braces")
	assert.True(t, got.Editable, "a draft's text can be changed in place")

	got, err = f.svc.InvoicePayment(context.Background(), "inv-c")
	require.NoError(t, err)
	assert.Empty(t, got.Text, "a credit note asks for nothing")

	_, err = f.svc.InvoicePayment(context.Background(), "ext-1")
	assert.ErrorIs(t, err, invoices.ErrExternalNotHere)
}

func TestSamplePaymentText(t *testing.T) {
	f := setup(t)

	got, err := f.svc.SamplePaymentText(context.Background(), "Pay {amount} to {iban}, {payment_reference}. {oops}", "en")

	require.NoError(t, err)
	assert.Regexp(t, `^Pay €36\.24 to NL91ABNA0417164300, RF\d\d \d{4} 0001\. \{oops\}$`, got)
}

func TestInvoicePayment_anIssuedInvoiceKeepsItsText(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	inv := &invoices.Invoice{ID: "inv-9", Number: "2026-0009", Status: invoices.Issued, Language: "nl", IssueDate: &day, DueDate: &day,
		Currency: "EUR", WorkflowID: &trade.ID, PaymentText: "Betaal zoals afgesproken.", BillTo: invoices.BillTo{Name: "Jan Voorbeeld"}}
	f := withWorkflows(t, stubWorkflows{trade}, stubInvoices{"inv-9": inv})

	got, err := f.svc.InvoicePayment(context.Background(), "inv-9")
	require.NoError(t, err)
	assert.Equal(t, "Betaal zoals afgesproken.", got.Text, "as issued, whatever the workflow says now")
	assert.False(t, got.Editable, "an issued invoice keeps its text")

	_, err = f.svc.InvoicePDF(context.Background(), "inv-9")
	require.NoError(t, err)
	assert.Equal(t, "Betaal zoals afgesproken.", f.r.doc.PaymentText)
}

func TestPaymentText_fillsInTheIssuedInvoice(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	due := day.AddDate(0, 0, 30)
	inv := invoices.Invoice{Number: "2026-0009", Status: invoices.Issued, Language: "nl", IssueDate: &day, DueDate: &due,
		Currency: "EUR", WorkflowID: &trade.ID, BillTo: invoices.BillTo{Name: "Jan Voorbeeld"},
		Lines: []invoices.Line{{Description: "Koffie", QuantityMilli: 1000, UnitPriceMinor: 1000, VATRateBasisPoints: 2100}}}
	f := withWorkflows(t, stubWorkflows{trade}, stubInvoices{})

	got, err := f.svc.PaymentText(context.Background(), inv, false)

	require.NoError(t, err)
	assert.Equal(t, "Betaal € 12,10 voor 27-12-2026 met kenmerk RF09 2026 0009.", got)

	paid, err := f.svc.PaymentText(context.Background(), inv, true)

	require.NoError(t, err)
	assert.Equal(t, workflows.StandardPaidPaymentText("nl"), paid, "the paid text: trade has none of its own")
}

func TestInvoicePayment_issuedIsFinal(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	inv := &invoices.Invoice{ID: "inv-9", Number: "2026-0009", Status: invoices.Issued, Language: "nl", IssueDate: &day, DueDate: &day,
		Currency: "EUR", WorkflowID: &trade.ID, BillTo: invoices.BillTo{Name: "Jan Voorbeeld"}}
	f := withWorkflows(t, stubWorkflows{trade}, stubInvoices{"inv-9": inv})

	got, err := f.svc.InvoicePayment(context.Background(), "inv-9")

	require.NoError(t, err)
	assert.Equal(t, "RF0920260009", got.Reference)
	assert.False(t, got.Provisional)
	assert.False(t, got.Editable)
}

func TestDraftPayment_aNewInvoiceNotSavedYet(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	plain := workflows.Workflow{ID: "wf-t", Name: "Trade", NumberFormat: "T{number}",
		PaymentTexts: map[string]string{"en": "Pay {amount} by {due_date}, number {invoice_number}, reference {payment_reference}."}}
	f := withWorkflows(t, stubWorkflows{plain}, stubInvoices{})
	inv := invoices.Invoice{Status: invoices.Draft, Language: "en", IssueDate: &day, PaymentTermDays: 7, Currency: "EUR", WorkflowID: &plain.ID,
		Lines: []invoices.Line{{Description: "Coffee", QuantityMilli: 2000, UnitPriceMinor: 500, VATRateBasisPoints: 2100}}}

	got, err := f.svc.DraftPayment(context.Background(), inv)

	require.NoError(t, err)
	assert.Equal(t, "Pay €12.10 by 04-12-2026, number T42, reference RF13 T42.", got.Text)
	assert.True(t, got.Provisional)
	assert.True(t, got.Editable)
	assert.Equal(t, "Pay {amount} by {due_date}, number {invoice_number}, reference {payment_reference}.", got.Template)
	assert.Equal(t, "Trade", got.Workflow.Name)

	note := inv
	note.CreditsInvoiceID = &plain.ID
	got, err = f.svc.DraftPayment(context.Background(), note)
	require.NoError(t, err)
	assert.Empty(t, got.Text, "a credit note asks for nothing")
}

func TestInvoicePDF_aDraftShowsTheExpectedReference(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	draft := &invoices.Invoice{ID: "inv-d", Status: invoices.Draft, Language: "nl", IssueDate: &day, PaymentTermDays: 30, Currency: "EUR",
		WorkflowID: &trade.ID, BillTo: invoices.BillTo{Name: "Jan Voorbeeld"}}
	f := withWorkflows(t, stubWorkflows{trade}, stubInvoices{"inv-d": draft})

	_, err := f.svc.InvoicePDF(context.Background(), "inv-d")

	require.NoError(t, err)
	assert.Equal(t, "Betaal € 0,00 voor 27-12-2026 met kenmerk RF63 2026 0007.", f.r.doc.PaymentText)
	assert.Empty(t, f.r.doc.Number, "the draft itself stays unnumbered")
}

// SaysPaid: an issued invoice whose kept text is its workflow's paid text
// (issued with nothing left to pay). Derived from the text it keeps, not
// stored apart.
func TestInvoicePayment_saysPaid(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	due := day.AddDate(0, 0, 30)
	issued := func(id, text string) *invoices.Invoice {
		return &invoices.Invoice{ID: id, Number: "2026-0009", Status: invoices.Issued, Language: "nl", IssueDate: &day, DueDate: &due,
			Currency: "EUR", WorkflowID: &trade.ID, PaymentText: text, BillTo: invoices.BillTo{Name: "Jan Voorbeeld"},
			Lines: []invoices.Line{{Description: "Koffie", QuantityMilli: 1000, UnitPriceMinor: 1000, VATRateBasisPoints: 2100}}}
	}
	draft := issued("inv-d", "")
	draft.Status, draft.Number = invoices.Draft, ""
	all := stubInvoices{
		"inv-paid": issued("inv-paid", workflows.StandardPaidPaymentText("nl")),
		"inv-pay":  issued("inv-pay", "Betaal € 12,10 voor 27-12-2026 met kenmerk RF09 2026 0009."),
		"inv-old":  issued("inv-old", ""),
		"inv-d":    draft,
	}
	f := withWorkflows(t, stubWorkflows{trade}, all)
	for id, want := range map[string]bool{"inv-paid": true, "inv-pay": false, "inv-old": false, "inv-d": false} {
		got, err := f.svc.InvoicePayment(context.Background(), id)
		require.NoError(t, err)
		assert.Equal(t, want, got.SaysPaid, id)

		says, err := f.svc.SaysPaid(context.Background(), *all[id])
		require.NoError(t, err)
		assert.Equal(t, want, says, id)
	}
}

// SaysPaid with a workflow whose paid text the shop wrote itself: an
// invoice keeping that text says paid, and so does one issued with the
// standard paid text before the shop wrote its own (#180).
func TestInvoicePayment_saysPaidWithTheWorkflowsOwnPaidText(t *testing.T) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	due := day.AddDate(0, 0, 30)
	own := trade
	own.PaidPaymentTexts = map[string]string{"nl": "Factuur {invoice_number} is al betaald, dank je!"}
	issued := func(id, text string) *invoices.Invoice {
		return &invoices.Invoice{ID: id, Number: "2026-0009", Status: invoices.Issued, Language: "nl", IssueDate: &day, DueDate: &due,
			Currency: "EUR", WorkflowID: &own.ID, PaymentText: text, BillTo: invoices.BillTo{Name: "Jan Voorbeeld"},
			Lines: []invoices.Line{{Description: "Koffie", QuantityMilli: 1000, UnitPriceMinor: 1000, VATRateBasisPoints: 2100}}}
	}
	all := stubInvoices{
		"inv-own":      issued("inv-own", "Factuur 2026-0009 is al betaald, dank je!"),
		"inv-standard": issued("inv-standard", workflows.StandardPaidPaymentText("nl")),
		"inv-pay":      issued("inv-pay", "Betaal € 12,10 voor 27-12-2026 met kenmerk RF09 2026 0009."),
		"inv-other":    issued("inv-other", "Factuur 2026-0001 is al betaald, dank je!"),
	}
	f := withWorkflows(t, stubWorkflows{own}, all)
	for id, want := range map[string]bool{"inv-own": true, "inv-standard": true, "inv-pay": false, "inv-other": false} {
		says, err := f.svc.SaysPaid(context.Background(), *all[id])
		require.NoError(t, err)
		assert.Equal(t, want, says, id)
	}
}
