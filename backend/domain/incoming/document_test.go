package incoming_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
)

var day = time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)

func str(s string) *string { return &s }

func line(desc string, qtyMilli, price int64, rate int) incoming.Line {
	return incoming.Line{Description: desc, QuantityMilli: qtyMilli, UnitPriceMinor: price, VATCodeID: str("vat-" + desc), VATRateBasisPoints: rate}
}

func draft(t *testing.T, kind incoming.Kind, lines ...incoming.Line) *incoming.Document {
	t.Helper()
	d, err := incoming.New("tenant-1", kind, "EUR", day)
	require.NoError(t, err)
	d.ID = "doc-1"
	require.NoError(t, d.Revise(incoming.Input{
		SupplierID: str("sup-1"), Reference: " INV-17 ", DocumentDate: &day, Currency: "EUR", Lines: lines,
	}, day))
	return d
}

func booked(t *testing.T, lines ...incoming.Line) *incoming.Document {
	t.Helper()
	d := draft(t, incoming.PurchaseInvoice, lines...)
	require.NoError(t, d.Book(day))
	return d
}

func TestNew_RefusesUnknownKindAndCurrency(t *testing.T) {
	_, err := incoming.New("t", "memo", "EUR", day)
	assert.ErrorIs(t, err, incoming.ErrInvalidKind)
	_, err = incoming.New("t", incoming.Receipt, "eur", day)
	assert.ErrorIs(t, err, incoming.ErrInvalidCurrency)
}

func TestRevise_TrimsAndNumbersLines(t *testing.T) {
	d := draft(t, incoming.PurchaseInvoice, line(" Paper ", 2000, 500, 2100), line("Ink", 1000, 1000, 2100))
	assert.Equal(t, "INV-17", d.Reference)
	assert.Equal(t, "Paper", d.Lines[0].Description)
	assert.Equal(t, 1, d.Lines[1].Position)
}

func TestRevise_Refused(t *testing.T) {
	before := day.AddDate(0, 0, -1)
	long := make([]byte, 101)
	for i := range long {
		long[i] = 'x'
	}
	cases := []struct {
		name string
		kind incoming.Kind
		in   incoming.Input
		want error
	}{
		{"due before date", incoming.PurchaseInvoice, incoming.Input{Currency: "EUR", DocumentDate: &day, DueDate: &before}, incoming.ErrDueBeforeDate},
		{"long reference", incoming.PurchaseInvoice, incoming.Input{Currency: "EUR", Reference: string(long)}, incoming.ErrReferenceTooLong},
		{"currency", incoming.Receipt, incoming.Input{Currency: "€"}, incoming.ErrInvalidCurrency},
		{"lines on general", incoming.General, incoming.Input{Currency: "EUR", Lines: []incoming.Line{line("a", 1000, 1, 0)}}, incoming.ErrLinesOnGeneral},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, err := incoming.New("t", tc.kind, "EUR", day)
			require.NoError(t, err)
			assert.ErrorIs(t, d.Revise(tc.in, day), tc.want)
		})
	}
}

func TestBook_NeedsACompleteDocument(t *testing.T) {
	noVAT := line("a", 1000, 100, 0)
	noVAT.VATCodeID = nil
	cases := []struct {
		name string
		doc  func() *incoming.Document
		want error
	}{
		{"no supplier", func() *incoming.Document {
			d := draft(t, incoming.PurchaseInvoice, line("a", 1000, 1, 0))
			d.SupplierID = nil
			return d
		}, incoming.ErrSupplierMissing},
		{"no reference", func() *incoming.Document {
			d := draft(t, incoming.PurchaseInvoice, line("a", 1000, 1, 0))
			d.Reference = ""
			return d
		}, incoming.ErrReferenceMissing},
		{"no date", func() *incoming.Document {
			d := draft(t, incoming.Receipt, line("a", 1000, 1, 0))
			d.DocumentDate = nil
			return d
		}, incoming.ErrDateMissing},
		{"no lines", func() *incoming.Document { return draft(t, incoming.Receipt) }, incoming.ErrNoLines},
		{"no VAT", func() *incoming.Document { return draft(t, incoming.Receipt, noVAT) }, incoming.ErrLineVATMissing},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.ErrorIs(t, tc.doc().Book(day), tc.want)
		})
	}
}

func TestBook_ReceiptWithoutSupplierAndDueOnItsDate(t *testing.T) {
	d := draft(t, incoming.Receipt, line("Coffee", 1000, 350, 900))
	d.SupplierID, d.Reference = nil, ""

	require.NoError(t, d.Book(day))

	assert.Equal(t, incoming.Booked, d.Status)
	assert.Equal(t, day, *d.DueDate)
	assert.ErrorIs(t, d.Revise(incoming.Input{Currency: "EUR"}, day), incoming.ErrNotDraft)
}

func TestSetDelivery_OnlyOnAPurchaseOrderDraft(t *testing.T) {
	d := draft(t, incoming.PurchaseInvoice, line("Coffee", 1000, 350, 900))
	delivery := "delivery-1"
	assert.ErrorIs(t, d.SetDelivery(&delivery, day), incoming.ErrNoPurchaseOrder)

	rec := "rec-1"
	d.ReceivingRecordID = &rec
	require.NoError(t, d.SetDelivery(&delivery, day))
	assert.Equal(t, delivery, *d.DeliveryID)
	require.NoError(t, d.SetDelivery(nil, day))
	assert.Nil(t, d.DeliveryID)

	require.NoError(t, d.Book(day))
	assert.ErrorIs(t, d.SetDelivery(&delivery, day), incoming.ErrNotDraft)
}

func TestBook_GeneralDocumentNeedsOnlyItsDate(t *testing.T) {
	d := draft(t, incoming.General)
	require.NoError(t, d.Book(day))
	assert.Nil(t, d.DueDate)
	assert.Equal(t, incoming.StateNone, d.Settlement(day).State)
}

func TestTotals_ExcludingAndIncludingVAT(t *testing.T) {
	d := draft(t, incoming.PurchaseInvoice, line("a", 2000, 1000, 2100), line("b", 1000, 1000, 900))
	assert.Equal(t, incoming.Totals{Net: 3000, VAT: 510, Gross: 3510, ByRate: []incoming.RateTotal{
		{RateBasisPoints: 2100, Net: 2000, VAT: 420}, {RateBasisPoints: 900, Net: 1000, VAT: 90}}}, d.Totals())

	d.PricesIncludeTax = true
	tot := d.Totals()
	assert.Equal(t, int64(3000), tot.Gross)
	assert.Equal(t, int64(347+83), tot.VAT)
}

func TestTotals_SelfAssessedVATIsNotPayable(t *testing.T) {
	rc := line("rc", 1000, 1000, 2100)
	rc.SelfAssessed = true
	d := draft(t, incoming.PurchaseInvoice, line("a", 1000, 1000, 2100), rc)
	tot := d.Totals()
	assert.Equal(t, int64(2000), tot.Net)
	assert.Equal(t, int64(210), tot.VAT, "only the VAT the supplier charged")
	assert.Equal(t, int64(210), tot.SelfAssessedVAT)
	assert.Equal(t, int64(2210), tot.Gross)
	assert.Equal(t, []incoming.RateTotal{
		{RateBasisPoints: 2100, Net: 1000, VAT: 210},
		{RateBasisPoints: 2100, Net: 1000, VAT: 210, SelfAssessed: true}}, tot.ByRate)

	// The supplier charged no VAT, so a price "including VAT" is the net.
	d.PricesIncludeTax = true
	tot = d.Totals()
	assert.Equal(t, int64(1000+826), tot.Net)
	assert.Equal(t, int64(210), tot.SelfAssessedVAT)
	assert.Equal(t, int64(2000), tot.Gross)

	d.Lines = d.Lines[1:]
	require.NoError(t, d.Book(day))
	d.Payments = []incoming.Payment{{AmountMinor: 1000}}
	assert.Equal(t, incoming.StatePaid, d.Settlement(day).State, "paid at the net amount")
}

func TestSettlement_States(t *testing.T) {
	d := booked(t, line("a", 1000, 1000, 0))
	d.DueDate = &day
	assert.Equal(t, incoming.StateOpen, d.Settlement(day).State)
	assert.Equal(t, incoming.StateOverdue, d.Settlement(day.AddDate(0, 0, 1)).State)

	d.Payments = []incoming.Payment{{AmountMinor: 400}}
	s := d.Settlement(day)
	assert.Equal(t, incoming.StatePartlyPaid, s.State)
	assert.Equal(t, int64(600), s.Balance)

	d.Payments = append(d.Payments, incoming.Payment{AmountMinor: 600})
	assert.Equal(t, incoming.StatePaid, d.Settlement(day).State)

	d.Payments = append(d.Payments, incoming.Payment{AmountMinor: 1})
	assert.Equal(t, incoming.StateOverpaid, d.Settlement(day).State)

	assert.Equal(t, incoming.StateNone, draft(t, incoming.Receipt, line("a", 1000, 1, 0)).Settlement(day).State)
}

func TestNewPayment(t *testing.T) {
	d := booked(t, line("a", 1000, 1000, 0))
	p, err := d.NewPayment(day.Add(5*time.Hour), 1000, " bank ", day)
	require.NoError(t, err)
	assert.Equal(t, day, p.PaidOn)
	assert.Equal(t, "bank", p.Note)

	_, err = d.NewPayment(day, 0, "", day)
	assert.ErrorIs(t, err, incoming.ErrPaymentZero)
	_, err = d.NewPayment(day.AddDate(0, 0, 1), 1, "", day)
	assert.ErrorIs(t, err, incoming.ErrPaymentInFuture)
	_, err = draft(t, incoming.Receipt, line("a", 1000, 1, 0)).NewPayment(day, 1, "", day)
	assert.ErrorIs(t, err, incoming.ErrNotBooked)
}

func TestReopen(t *testing.T) {
	d := booked(t, line("a", 1000, 1000, 0))
	d.Payments = []incoming.Payment{{AmountMinor: 1}}
	assert.ErrorIs(t, d.Reopen(day), incoming.ErrHasPayments)
	d.Payments = nil
	require.NoError(t, d.Reopen(day))
	assert.Equal(t, incoming.Draft, d.Status)
	assert.ErrorIs(t, d.Reopen(day), incoming.ErrNotDraft)
}

func TestSetKind(t *testing.T) {
	d := draft(t, incoming.Receipt, line("a", 1000, 1, 0))
	require.NoError(t, d.SetKind(incoming.General))
	assert.Empty(t, d.Lines)
	assert.ErrorIs(t, d.SetKind("x"), incoming.ErrInvalidKind)
}

func TestCheckFile(t *testing.T) {
	assert.NoError(t, incoming.CheckFile("application/pdf", 10))
	assert.NoError(t, incoming.CheckFile("image/jpeg", incoming.MaxFileBytes))
	assert.NoError(t, incoming.CheckFile("text/xml; charset=utf-8", 10))
	assert.ErrorIs(t, incoming.CheckFile("text/html; charset=utf-8", 10), incoming.ErrFileType)
	assert.ErrorIs(t, incoming.CheckFile("application/pdf", 0), incoming.ErrFileType)
	assert.ErrorIs(t, incoming.CheckFile("application/pdf", incoming.MaxFileBytes+1), incoming.ErrFileTooLarge)
}

func TestWaitingPayment_isOneNotMatchedWithTheBankNorBookedElsewhere(t *testing.T) {
	day := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	tx := "tx-1"
	d := incoming.Document{Payments: []incoming.Payment{
		{ID: "p-bank", PaidOn: day, AmountMinor: 700, BankTransactionID: &tx, BankLink: "manual"},
		{ID: "p-open", PaidOn: day, AmountMinor: 700},
	}}
	p, ok := d.WaitingPayment(day, 700)
	require.True(t, ok)
	assert.Equal(t, "p-open", p.ID)
	_, ok = d.WaitingPayment(day, -700)
	assert.False(t, ok)
}

func TestFillCategories_onlyLinesWithoutOne(t *testing.T) {
	now := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	d := incoming.Document{Status: incoming.Booked, Lines: []incoming.Line{
		{Position: 0, LedgerAccountID: str("acc-office")},
		{Position: 1},
		{Position: 2},
	}}
	n := d.FillCategories(map[int]string{0: "acc-x", 1: "acc-van", 5: "acc-y"}, now)
	assert.Equal(t, 1, n)
	assert.Equal(t, str("acc-office"), d.Lines[0].LedgerAccountID)
	assert.Equal(t, str("acc-van"), d.Lines[1].LedgerAccountID)
	assert.Nil(t, d.Lines[2].LedgerAccountID)
	assert.Equal(t, now, d.UpdatedAt)
}
