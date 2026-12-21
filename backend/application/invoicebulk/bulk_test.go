package invoicebulk_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/application/invoicebulk"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

var today = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)

// fake is both services, over invoices in memory.
type fake struct {
	byID     map[string]*invoices.Invoice
	emails   map[string][]string
	issued   []string
	sent     []invoices.SendRequest
	paid     map[string]int64
	deleted  []string
	pdfNames map[string]string
	// orderPay is the state of each invoice's order payment; none when
	// not set. Issuing a ready one records it.
	orderPay map[string]appinvoices.OrderPaymentState
}

func newFake(list ...invoices.Invoice) *fake {
	f := &fake{byID: map[string]*invoices.Invoice{}, emails: map[string][]string{}, paid: map[string]int64{}, pdfNames: map[string]string{},
		orderPay: map[string]appinvoices.OrderPaymentState{}}
	for i := range list {
		inv := list[i]
		f.byID[inv.ID] = &inv
	}
	return f
}

func (f *fake) Get(_ context.Context, id string) (*invoices.Invoice, error) {
	inv, ok := f.byID[id]
	if !ok {
		return nil, invoices.ErrNotFound
	}
	c := *inv
	return &c, nil
}

func (f *fake) IssueByHand(_ context.Context, id string) (*invoices.Invoice, error) {
	inv := f.byID[id]
	inv.Status = invoices.Issued
	f.issued = append(f.issued, id)
	if f.orderPay[id] == appinvoices.OrderPaymentReady {
		f.orderPay[id] = appinvoices.OrderPaymentRecorded
	}
	return inv, nil
}

func (f *fake) OrderPayment(_ context.Context, id string) (*appinvoices.OrderPayment, error) {
	if _, ok := f.byID[id]; !ok {
		return nil, invoices.ErrNotFound
	}
	st, ok := f.orderPay[id]
	if !ok {
		st = appinvoices.OrderPaymentNone
	}
	return &appinvoices.OrderPayment{State: st}, nil
}

func (f *fake) DeleteDraft(_ context.Context, id string) error {
	if f.byID[id].Status != invoices.Draft {
		return invoices.ErrNotDraft
	}
	f.deleted = append(f.deleted, id)
	return nil
}

func (f *fake) RecordPayment(_ context.Context, id string, in appinvoices.PaymentInput) (*invoices.Invoice, error) {
	f.paid[id] = in.AmountMinor
	return f.byID[id], nil
}

func (f *fake) InvoiceEmail(_ context.Context, id string) (*appdocuments.InvoiceEmail, error) {
	if err := f.byID[id].CanSend(); err != nil {
		return nil, err
	}
	return &appdocuments.InvoiceEmail{To: f.emails[id], Subject: "Invoice {invoice_number}", Body: "Hello"}, nil
}

func (f *fake) SendIssued(_ context.Context, id string, in invoices.SendRequest) (*invoices.Send, error) {
	if err := f.byID[id].CanSend(); err != nil {
		return nil, err
	}
	f.sent = append(f.sent, in)
	return &invoices.Send{InvoiceID: id, Method: in.Method}, nil
}

func (f *fake) InvoicePDF(_ context.Context, id string) (*appdocuments.File, error) {
	name, ok := f.pdfNames[id]
	if !ok {
		return nil, invoices.ErrNotFound
	}
	return &appdocuments.File{Name: name, Data: []byte("%PDF " + id)}, nil
}

func invoice(id string, status invoices.Status) invoices.Invoice {
	vat := "vat-21"
	due := today.AddDate(0, 0, 14)
	return invoices.Invoice{ID: id, Status: status, Number: "2026-" + id, DueDate: &due, Currency: "EUR",
		BillTo: invoices.BillTo{Name: "Example Shop B.V."},
		Lines:  []invoices.Line{{Description: "Coffee", QuantityMilli: 1000, UnitPriceMinor: 1000, VATCodeID: &vat, VATRateBasisPoints: 2100}}}
}

func service(f *fake) *invoicebulk.Service {
	return invoicebulk.New(f, f).WithClock(func() time.Time { return today })
}

func codes(out []invoices.BulkOutcome) map[string]string {
	m := map[string]string{}
	for _, o := range out {
		m[o.InvoiceID] = o.Code()
	}
	return m
}

func TestSend_EmailsEachWithItsWorkflowEmail(t *testing.T) {
	external := invoice("3", invoices.Issued)
	external.External = true
	f := newFake(invoice("1", invoices.Issued), invoice("2", invoices.Issued), external)
	f.emails["1"] = []string{"billing@example.com"}

	out, err := service(f).Send(context.Background(), []string{"1", "2", "3"}, invoicebulk.SendInput{AttachUBL: true, Key: "run-1"})

	require.NoError(t, err)
	assert.Equal(t, map[string]string{"1": "", "2": "INVOICE_BULK_NO_EMAIL", "3": "INVOICE_EXTERNAL_NOT_HERE"}, codes(out))
	require.Len(t, f.sent, 1)
	assert.Equal(t, invoices.SendRequest{Method: invoices.SendEmail, Recipients: []string{"billing@example.com"},
		Subject: "Invoice {invoice_number}", Body: "Hello", AttachUBL: true, IdempotencyKey: "run-1:1"}, f.sent[0], "one run, one key per invoice")
}

func TestSend_DraftsOnlyWhenAsked(t *testing.T) {
	f := newFake(invoice("1", invoices.Draft))
	f.emails["1"] = []string{"billing@example.com"}

	out, err := service(f).Send(context.Background(), []string{"1"}, invoicebulk.SendInput{})
	require.NoError(t, err)
	assert.Equal(t, "INVOICE_NOT_ISSUED", out[0].Code())
	assert.Empty(t, f.issued)

	out, err = service(f).Send(context.Background(), []string{"1"}, invoicebulk.SendInput{IssueDrafts: true})
	require.NoError(t, err)
	assert.True(t, out[0].OK())
	assert.Equal(t, []string{"1"}, f.issued)
}

// An order paid at checkout whose payment cannot be recorded leaves its
// invoice open, asking to be paid: bulk sending holds it back and says
// why, so the customer is not asked to pay again (#174). Paid and
// recorded, or not paid at checkout, it is sent.
func TestSend_HoldsBackAnInvoiceWhoseCheckoutPaymentIsNotRecorded(t *testing.T) {
	f := newFake(invoice("unmapped", invoices.Draft), invoice("mapped", invoices.Draft), invoice("unpaid", invoices.Draft),
		invoice("old", invoices.Issued), invoice("differs", invoices.Issued))
	for _, id := range []string{"unmapped", "mapped", "unpaid", "old", "differs"} {
		f.emails[id] = []string{"billing@example.com"}
	}
	f.orderPay["unmapped"] = appinvoices.OrderPaymentNoAccount
	f.orderPay["mapped"] = appinvoices.OrderPaymentReady
	f.orderPay["unpaid"] = appinvoices.OrderPaymentNotPaid
	f.orderPay["old"] = appinvoices.OrderPaymentNotBooked
	f.orderPay["differs"] = appinvoices.OrderPaymentDiffers

	out, err := service(f).Send(context.Background(), []string{"unmapped", "mapped", "unpaid", "old", "differs"}, invoicebulk.SendInput{IssueDrafts: true})

	require.NoError(t, err)
	assert.Equal(t, map[string]string{"unmapped": "INVOICE_BULK_ORDER_PAYMENT_NOT_RECORDED", "mapped": "", "unpaid": "",
		"old": "INVOICE_BULK_ORDER_PAYMENT_NOT_RECORDED", "differs": "INVOICE_BULK_ORDER_PAYMENT_NOT_RECORDED"}, codes(out))
	reasons := map[string]string{}
	for _, o := range out {
		reasons[o.InvoiceID] = o.Reason()
	}
	assert.Equal(t, map[string]string{"unmapped": "no_account", "mapped": "", "unpaid": "", "old": "not_booked", "differs": "amounts_differ"}, reasons)
	assert.Equal(t, []string{"unmapped", "mapped", "unpaid"}, f.issued, "issued all the same, as by hand")
	assert.Len(t, f.sent, 2, "only the paid-and-recorded and the unpaid one are emailed")
}

func TestMarkSent(t *testing.T) {
	f := newFake(invoice("1", invoices.Issued), invoice("2", invoices.Draft))

	out, err := service(f).MarkSent(context.Background(), []string{"1", "2", "nope"}, true, "")

	require.NoError(t, err)
	assert.Equal(t, map[string]string{"1": "", "2": "", "nope": "INVOICE_NOT_FOUND"}, codes(out))
	require.Len(t, f.sent, 2)
	assert.Equal(t, invoices.SendManual, f.sent[0].Method)
}

func TestPay_TheRestOfEachOpenInvoice(t *testing.T) {
	part := invoice("2", invoices.Issued)
	part.Payments = []invoices.Payment{{AmountMinor: 210}}
	f := newFake(invoice("1", invoices.Issued), part, invoice("3", invoices.Draft))

	out, err := service(f).Pay(context.Background(), []string{"1", "2", "3"})

	require.NoError(t, err)
	assert.Equal(t, map[string]string{"1": "", "2": "", "3": "INVOICE_NOT_ISSUED"}, codes(out))
	assert.Equal(t, map[string]int64{"1": 1210, "2": 1000}, f.paid)
}

func TestDelete_OnlyDrafts(t *testing.T) {
	f := newFake(invoice("1", invoices.Draft), invoice("2", invoices.Issued))

	out, err := service(f).Delete(context.Background(), []string{"1", "2"})

	require.NoError(t, err)
	assert.Equal(t, map[string]string{"1": "", "2": "INVOICE_NOT_DRAFT"}, codes(out))
	assert.Equal(t, []string{"1"}, f.deleted)
}

func TestPDFs_OneZip(t *testing.T) {
	f := newFake(invoice("1", invoices.Issued), invoice("2", invoices.Issued), invoice("3", invoices.Draft))
	f.pdfNames["1"] = "invoice-2026-1.pdf"
	f.pdfNames["2"] = "invoice-2026-1.pdf" // same name twice
	// 3 cannot be printed

	file, out, err := service(f).PDFs(context.Background(), []string{"1", "2", "3"})

	require.NoError(t, err)
	assert.Equal(t, map[string]string{"1": "", "2": "", "3": "INVOICE_NOT_FOUND"}, codes(out))
	require.NotNil(t, file)
	assert.Equal(t, "invoices-2026-12-02.zip", file.Name)
	zr, err := zip.NewReader(bytes.NewReader(file.Data), int64(len(file.Data)))
	require.NoError(t, err)
	got := map[string]string{}
	for _, zf := range zr.File {
		rc, err := zf.Open()
		require.NoError(t, err)
		b, _ := io.ReadAll(rc)
		rc.Close()
		got[zf.Name] = string(b)
	}
	assert.Equal(t, map[string]string{"invoice-2026-1.pdf": "%PDF 1", "invoice-2026-1 (2).pdf": "%PDF 2"}, got)
}

func TestPDFs_NoneMeansNoFile(t *testing.T) {
	f := newFake(invoice("1", invoices.Issued))

	file, out, err := service(f).PDFs(context.Background(), []string{"1"})

	require.NoError(t, err)
	assert.Nil(t, file)
	assert.False(t, out[0].OK())
}

func TestBulk_SelectionChecked(t *testing.T) {
	_, err := service(newFake()).Delete(context.Background(), nil)
	assert.ErrorIs(t, err, invoices.ErrBulkEmpty)
}
