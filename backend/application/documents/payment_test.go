package documents_test

import (
	"context"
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

func withWorkflows(t *testing.T, list stubWorkflows, invs stubInvoices) fixture {
	return setup(t, func(d *appdocuments.Deps) { d.Workflows, d.Invoices = list, invs })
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
	assert.Equal(t, "Please pay €0.00 by 11-12-2026 to NL91ABNA0417164300 (Example Shop B.V.), mentioning —.", got.Text,
		"a draft: the standard text, due as if issued on its date, no reference yet")
	assert.Empty(t, got.Reference)
	assert.Equal(t, "Standard", got.Workflow.Name)
	assert.Empty(t, got.Workflow.ID)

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

	got, err := f.svc.PaymentText(context.Background(), inv)

	require.NoError(t, err)
	assert.Equal(t, "Betaal € 12,10 voor 27-12-2026 met kenmerk RF09 2026 0009.", got)
}
