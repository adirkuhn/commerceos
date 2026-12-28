package invoices_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// memFiles is file storage in memory.
type memFiles struct {
	files   map[string][]byte
	deleted []string
	failGet bool
}

func newMemFiles() *memFiles { return &memFiles{files: map[string][]byte{}} }

func (m *memFiles) Save(_ context.Context, tenantID, filename string, data io.Reader) (string, error) {
	b, err := io.ReadAll(data)
	if err != nil {
		return "", err
	}
	url := fmt.Sprintf("mem://%s/%d-%s", tenantID, len(m.files)+len(m.deleted), filename)
	m.files[url] = b
	return url, nil
}

func (m *memFiles) Delete(_ context.Context, url string) error {
	delete(m.files, url)
	m.deleted = append(m.deleted, url)
	return nil
}

func (m *memFiles) Get(_ context.Context, url string) (io.ReadCloser, error) {
	b, ok := m.files[url]
	if !ok || m.failGet {
		return nil, errors.New("gone")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

var pdfBytes = []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n")

func externalInput() appinvoices.ExternalInput {
	due := today.AddDate(0, 0, -10)
	return appinvoices.ExternalInput{
		Number: "OLD-17", Date: today.AddDate(0, 0, -40), DueDate: &due,
		Draft: appinvoices.DraftInput{CustomerID: str("cust-1"), Reference: "PO-7", Lines: []appinvoices.LineInput{coffee()}},
	}
}

func (d deps) external(t *testing.T, files *memFiles) *appinvoices.Service {
	return d.service(t).WithFiles(files)
}

func TestRecordExternal_IssuedWithItsOriginal(t *testing.T) {
	d, files := newDeps(), newMemFiles()

	inv, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), &appinvoices.Upload{Name: "factuur 17.pdf", Data: pdfBytes})

	require.NoError(t, err)
	assert.True(t, inv.External)
	assert.Equal(t, invoices.Issued, inv.Status)
	assert.Equal(t, "OLD-17", inv.Number)
	assert.Equal(t, "Example Shop B.V.", inv.BillTo.Name, "billed as the customer")
	assert.Equal(t, invoices.StateOverdue, inv.Settlement(today).State)
	require.NotNil(t, inv.File)
	assert.Equal(t, "factuur 17.pdf", inv.File.Name)
	assert.Equal(t, pdfBytes, files.files[inv.File.URL])
	assert.Empty(t, d.repo.counter, "the shop's own series is not touched")

	e, err := d.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "invoices.external_invoice.recorded", e.Subject)
	assert.NotContains(t, fmt.Sprint(e.Payload), "Example Shop", "no personal data in events")
	assert.NotContains(t, fmt.Sprint(e.Payload), "factuur 17")
}

func TestRecordExternal_WithoutAnOriginal(t *testing.T) {
	d, files := newDeps(), newMemFiles()

	inv, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), nil)

	require.NoError(t, err)
	assert.Nil(t, inv.File)
	assert.Empty(t, files.files)
}

func TestRecordExternal_RefusesABadOriginalBeforeStoringIt(t *testing.T) {
	d, files := newDeps(), newMemFiles()

	_, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), &appinvoices.Upload{Name: "x.html", Data: []byte("<html><body>hi</body></html>")})

	assert.ErrorIs(t, err, invoices.ErrExternalFileType)
	assert.Empty(t, files.files)
	assert.Empty(t, d.repo.byID)
}

func TestRecordExternal_FailingSaveLeavesNoFileBehind(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	d.repo.err = invoices.ErrExternalNumberTaken

	_, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), &appinvoices.Upload{Name: "a.pdf", Data: pdfBytes})

	assert.ErrorIs(t, err, invoices.ErrExternalNumberTaken)
	assert.Empty(t, files.files)
	assert.Len(t, files.deleted, 1)
}

func TestUpdateExternal_ReplacesFieldsAndTheOriginal(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	svc := d.external(t, files)
	inv, err := svc.RecordExternal(shopCtx(), externalInput(), &appinvoices.Upload{Name: "a.pdf", Data: pdfBytes})
	require.NoError(t, err)
	old := inv.File.URL

	in := externalInput()
	in.Number = "OLD-17b"
	in.Draft.Lines = append(in.Draft.Lines, coffee())
	got, err := d.external(t, files).UpdateExternal(shopCtx(), inv.ID, in, &appinvoices.Upload{Name: "b.png", Data: pngBytes()}, false)

	require.NoError(t, err)
	assert.Equal(t, "OLD-17b", got.Number)
	assert.True(t, got.External)
	assert.Len(t, got.Lines, 2)
	assert.Equal(t, "b.png", got.File.Name)
	assert.NotContains(t, files.files, old, "the old original is removed")
	assert.Contains(t, files.files, got.File.URL)
}

func TestUpdateExternal_DropsTheOriginal(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	inv, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), &appinvoices.Upload{Name: "a.pdf", Data: pdfBytes})
	require.NoError(t, err)

	got, err := d.external(t, files).UpdateExternal(shopCtx(), inv.ID, externalInput(), nil, true)

	require.NoError(t, err)
	assert.Nil(t, got.File)
	assert.Empty(t, files.files)
}

func TestUpdateAndDeleteExternal_RefusedOncePaid(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	inv, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), &appinvoices.Upload{Name: "a.pdf", Data: pdfBytes})
	require.NoError(t, err)
	_, err = d.external(t, files).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 100})
	require.NoError(t, err)

	_, err = d.external(t, files).UpdateExternal(shopCtx(), inv.ID, externalInput(), &appinvoices.Upload{Name: "b.pdf", Data: pdfBytes}, false)
	assert.ErrorIs(t, err, invoices.ErrExternalPaid)
	assert.ErrorIs(t, d.external(t, files).DeleteExternal(shopCtx(), inv.ID), invoices.ErrExternalPaid)
	assert.Len(t, files.files, 1, "the new original is not kept, the old one stays")
	assert.Contains(t, files.files, inv.File.URL)
}

func TestUpdateExternal_NotForTheShopsOwn(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	own, err := d.service(t).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{coffee()}})
	require.NoError(t, err)

	_, err = d.external(t, files).UpdateExternal(shopCtx(), own.ID, externalInput(), nil, false)
	assert.ErrorIs(t, err, invoices.ErrNotExternal)
	assert.ErrorIs(t, d.external(t, files).DeleteExternal(shopCtx(), own.ID), invoices.ErrNotExternal)
}

func TestDeleteExternal_RemovesItsOriginal(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	inv, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), &appinvoices.Upload{Name: "a.pdf", Data: pdfBytes})
	require.NoError(t, err)

	require.NoError(t, d.external(t, files).DeleteExternal(shopCtx(), inv.ID))

	assert.Empty(t, d.repo.byID)
	assert.Empty(t, files.files)
}

func TestExternalOriginal(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	inv, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), &appinvoices.Upload{Name: "factuur 17.pdf", Data: pdfBytes})
	require.NoError(t, err)

	got, err := d.external(t, files).ExternalOriginal(shopCtx(), inv.ID)

	require.NoError(t, err)
	assert.Equal(t, "factuur 17.pdf", got.Name)
	assert.Equal(t, "application/pdf", got.ContentType)
	assert.Equal(t, pdfBytes, got.Data)

	bare, err := d.external(t, files).RecordExternal(shopCtx(), func() appinvoices.ExternalInput { in := externalInput(); in.Number = "OLD-18"; return in }(), nil)
	require.NoError(t, err)
	_, err = d.external(t, files).ExternalOriginal(shopCtx(), bare.ID)
	assert.ErrorIs(t, err, invoices.ErrExternalNoFile)
}

func TestExternal_NoLayoutChange(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	inv, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), nil)
	require.NoError(t, err)

	_, err = d.service(t).SetLayout(shopCtx(), inv.ID, str("layout-1"))
	assert.ErrorIs(t, err, invoices.ErrExternalNotHere)
}

func pngBytes() []byte {
	return []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
}

func TestAttachExternalOriginal_AddsThePDFEvenWhenPaid(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	inv, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), nil)
	require.NoError(t, err)
	_, err = d.external(t, files).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: 100})
	require.NoError(t, err)
	before := len(d.outbox.Events)

	got, err := d.external(t, files).AttachExternalOriginal(shopCtx(), inv.ID, appinvoices.Upload{Name: "OLD-17.pdf", Data: pdfBytes})

	require.NoError(t, err)
	require.NotNil(t, got.File)
	assert.Equal(t, "OLD-17.pdf", got.File.Name)
	assert.Equal(t, pdfBytes, files.files[got.File.URL])
	assert.Equal(t, got.File, d.repo.byID[inv.ID].File)
	events := d.outbox.Events[before:]
	require.Len(t, events, 1)
	assert.Equal(t, "invoices.external_invoice.updated", events[0].Subject)
	assert.NotContains(t, fmt.Sprint(events[0].Payload), "OLD-17")
}

func TestAttachExternalOriginal_KeepsTheOneItHas(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	inv, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), &appinvoices.Upload{Name: "first.pdf", Data: pdfBytes})
	require.NoError(t, err)

	got, err := d.external(t, files).AttachExternalOriginal(shopCtx(), inv.ID, appinvoices.Upload{Name: "second.pdf", Data: pdfBytes})

	require.NoError(t, err)
	assert.Equal(t, "first.pdf", got.File.Name)
	assert.Len(t, files.files, 1, "the second file is not left behind")
}

func TestAttachExternalOriginal_OnlyOnAnExternalInvoice(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	draft, err := d.external(t, files).CreateDraft(shopCtx(), appinvoices.DraftInput{CustomerID: str("cust-1"), Lines: []appinvoices.LineInput{coffee()}})
	require.NoError(t, err)

	_, err = d.external(t, files).AttachExternalOriginal(shopCtx(), draft.ID, appinvoices.Upload{Name: "x.pdf", Data: pdfBytes})

	assert.ErrorIs(t, err, invoices.ErrNotExternal)
	assert.Empty(t, files.files)
}

// An imported invoice is credited here like the shop's own: the note
// takes the next number of the shop's series, the invoice keeps its own
// number, its original and stays external.
func TestCreditExternal_NumberedInTheShopsSeries(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	inv, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), &appinvoices.Upload{Name: "a.pdf", Data: pdfBytes})
	require.NoError(t, err)

	note, err := d.external(t, files).CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)
	assert.Equal(t, "OLD-17", note.CreditsNumber)
	assert.False(t, note.External)
	assert.Equal(t, -inv.Totals().Gross, note.Totals().Gross)

	note, err = d.external(t, files).Issue(shopCtx(), note.ID)
	require.NoError(t, err)
	assert.Equal(t, "2026-0001", note.Number, "the first number of the shop's own series")

	got, err := d.external(t, files).Get(shopCtx(), inv.ID)
	require.NoError(t, err)
	assert.True(t, got.External)
	assert.Equal(t, "OLD-17", got.Number)
	require.NotNil(t, got.File)
	assert.Equal(t, inv.File.URL, got.File.URL)
	assert.Contains(t, files.files, inv.File.URL)
	assert.Equal(t, invoices.StatePaid, got.Settlement(today).State, "fully credited, nothing left to pay")

	_, err = d.external(t, files).CreateCreditNote(shopCtx(), inv.ID)
	assert.ErrorIs(t, err, invoices.ErrNothingToCredit)
	_, err = d.external(t, files).UpdateExternal(shopCtx(), inv.ID, externalInput(), nil, false)
	assert.ErrorIs(t, err, invoices.ErrExternalCredited)
	assert.ErrorIs(t, d.external(t, files).DeleteExternal(shopCtx(), inv.ID), invoices.ErrExternalCredited)
}

// A paid imported invoice, credited, owes the customer a refund; the
// refund (a negative payment) settles it.
func TestCreditExternal_PaidThenRefunded(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	inv, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), nil)
	require.NoError(t, err)
	gross := inv.Totals().Gross
	_, err = d.external(t, files).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: gross})
	require.NoError(t, err)

	note, err := d.external(t, files).CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)
	note, err = d.external(t, files).Issue(shopCtx(), note.ID)
	require.NoError(t, err)

	got, err := d.external(t, files).Get(shopCtx(), inv.ID)
	require.NoError(t, err)
	assert.Equal(t, invoices.StateRefundDue, got.Settlement(today).State)

	got, err = d.external(t, files).RecordPayment(shopCtx(), inv.ID, appinvoices.PaymentInput{PaidOn: today, AmountMinor: -gross, Note: "refund"})
	require.NoError(t, err)
	assert.Equal(t, invoices.StatePaid, got.Settlement(today).State)
	assert.Zero(t, got.Settlement(today).Balance)
}

// Part of an imported invoice is credited; no more than is left.
func TestCreditExternal_InPart(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	inv, err := d.external(t, files).RecordExternal(shopCtx(), externalInput(), nil)
	require.NoError(t, err)
	note, err := d.external(t, files).CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)
	part := coffee()
	part.QuantityMilli = -1000
	_, err = d.external(t, files).UpdateDraft(shopCtx(), note.ID, appinvoices.DraftInput{Lines: []appinvoices.LineInput{part}})
	require.NoError(t, err)

	note, err = d.external(t, files).Issue(shopCtx(), note.ID)
	require.NoError(t, err)

	got, err := d.external(t, files).Get(shopCtx(), inv.ID)
	require.NoError(t, err)
	assert.Equal(t, inv.Totals().Gross+note.Totals().Gross, got.Settlement(today).Balance)
	assert.Positive(t, got.Settlement(today).Balance)
}

// A line charged elsewhere (an imported invoice) keeps the amounts it was
// charged, not quantity x a unit price rounded to the cent; its unit price
// shows them with their decimals (#301).
func TestRecordExternal_KeepsTheAmountsALineWasCharged(t *testing.T) {
	d, files := newDeps(), newMemFiles()
	in := externalInput()
	in.Draft.PricesIncludeTax = true
	in.Draft.Lines = []appinvoices.LineInput{appinvoices.LineInput{Description: "Coffee beans", QuantityMilli: 4000, UnitPriceMinor: 136,
		VATCodeID: str("sales_low")}.WithCharged(500, 45)}

	inv, err := d.external(t, files).RecordExternal(shopCtx(), in, nil)

	require.NoError(t, err)
	require.Len(t, inv.Lines, 1)
	assert.True(t, inv.Lines[0].Copied())
	assert.Equal(t, int64(545), inv.Totals().Gross, "not 4 x 1.36 = 5.44")
	assert.Equal(t, int64(500), inv.Totals().Net)
	assert.Equal(t, int64(13600), inv.Lines[0].UnitPriceE4(inv.PricesIncludeTax), "shown to the cent (#338), the total stays 5.45")
}
