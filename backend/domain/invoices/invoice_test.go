package invoices_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

func ptr(s string) *string { return &s }

var day = time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)

func line(desc string, qtyMilli, price int64, rate int) invoices.Line {
	return invoices.Line{Description: desc, QuantityMilli: qtyMilli, UnitPriceMinor: price, VATCodeID: ptr("vat"), VATRateBasisPoints: rate}
}

func draft(lines ...invoices.Line) invoices.Invoice {
	return invoices.Invoice{Status: invoices.Draft, Currency: "EUR", Language: "en", BillTo: invoices.BillTo{Name: "Jan Voorbeeld"}, PaymentTermDays: 14, Lines: lines}
}

func TestLine_Amount(t *testing.T) {
	assert.Equal(t, int64(2500), line("", 2000, 1250, 0).Amount(), "2 x 12.50")
	assert.Equal(t, int64(1875), line("", 1500, 1250, 0).Amount(), "1.5 x 12.50")
	assert.Equal(t, int64(416), line("", 333, 1250, 0).Amount(), "0.333 x 12.50 = 4.1625, rounded")
	assert.Equal(t, int64(-2500), line("", -2000, 1250, 0).Amount(), "negative quantities for returns")
	assert.Equal(t, int64(-416), line("", -333, 1250, 0).Amount(), "rounded away from zero")
}

func TestTotals_PricesExcludingVAT(t *testing.T) {
	inv := draft(line("a", 1000, 1000, 2100), line("b", 3000, 333, 2100), line("c", 1000, 500, 900), line("d", 1000, 200, 0))

	got := inv.Totals()

	// 21%: 10.00 + 9.99 = 19.99 net, VAT 4.1979 -> 4.20 once for the rate.
	assert.Equal(t, int64(1999+500+200), got.Net)
	assert.Equal(t, int64(420+45), got.VAT)
	assert.Equal(t, got.Net+got.VAT, got.Gross)
	require.Len(t, got.ByRate, 3)
	assert.Equal(t, invoices.RateTotal{RateBasisPoints: 2100, Net: 1999, VAT: 420}, got.ByRate[0])
	assert.Equal(t, invoices.RateTotal{RateBasisPoints: 900, Net: 500, VAT: 45}, got.ByRate[1])
	assert.Equal(t, invoices.RateTotal{RateBasisPoints: 0, Net: 200, VAT: 0}, got.ByRate[2])
}

func TestTotals_PricesIncludingVAT(t *testing.T) {
	inv := draft(line("a", 1000, 1210, 2100), line("b", 2000, 109, 900))
	inv.PricesIncludeTax = true

	got := inv.Totals()

	assert.Equal(t, int64(1210+218), got.Gross, "what the customer pays is what was typed")
	assert.Equal(t, invoices.RateTotal{RateBasisPoints: 2100, Net: 1000, VAT: 210}, got.ByRate[0])
	assert.Equal(t, invoices.RateTotal{RateBasisPoints: 900, Net: 200, VAT: 18}, got.ByRate[1])
	assert.Equal(t, got.Gross-got.VAT, got.Net)
}

func TestIssue_NumbersDatesAndFreezes(t *testing.T) {
	inv := draft(line("a", 1000, 1000, 2100))

	require.NoError(t, inv.Issue("2026-0001", day))

	assert.Equal(t, invoices.Issued, inv.Status)
	assert.Equal(t, "2026-0001", inv.Number)
	require.NotNil(t, inv.IssueDate)
	assert.Equal(t, day, *inv.IssueDate)
	require.NotNil(t, inv.DueDate)
	assert.Equal(t, day.AddDate(0, 0, 14), *inv.DueDate)
}

func TestIssue_KeepsAChosenInvoiceDate(t *testing.T) {
	inv := draft(line("a", 1000, 1000, 2100))
	chosen := day.AddDate(0, 0, -3)
	inv.IssueDate = &chosen
	inv.PaymentTermDays = 0

	require.NoError(t, inv.Issue("2026-0002", day))

	assert.Equal(t, chosen, *inv.IssueDate)
	assert.Equal(t, chosen, *inv.DueDate, "a term of 0 days is due on the day")
}

func TestIssue_Rejects(t *testing.T) {
	noVAT := line("a", 1000, 1000, 0)
	noVAT.VATCodeID = nil
	cases := map[string]struct {
		inv  invoices.Invoice
		want error
	}{
		"no lines":           {draft(), invoices.ErrNoLines},
		"line without VAT":   {draft(noVAT), invoices.ErrLineVATMissing},
		"no one to bill":     {func() invoices.Invoice { i := draft(line("a", 1000, 1, 0)); i.BillTo.Name = " "; return i }(), invoices.ErrBillToMissing},
		"already issued":     {func() invoices.Invoice { i := draft(line("a", 1000, 1, 0)); i.Status = invoices.Issued; return i }(), invoices.ErrNotDraft},
		"line without words": {draft(line(" ", 1000, 1, 0)), invoices.ErrLineDescriptionMissing},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			inv := tc.inv
			assert.ErrorIs(t, inv.Issue("2026-0001", day), tc.want)
		})
	}
}

func TestValidateDraft(t *testing.T) {
	require.NoError(t, draft().ValidateDraft(), "a draft may be empty")

	bad := draft()
	bad.PaymentTermDays = 400
	assert.ErrorIs(t, bad.ValidateDraft(), invoices.ErrInvalidPaymentTerm)

	bad = draft()
	bad.Currency = "euro"
	assert.ErrorIs(t, bad.ValidateDraft(), invoices.ErrInvalidCurrency)

	bad = draft()
	bad.Language = "fr"
	assert.ErrorIs(t, bad.ValidateDraft(), invoices.ErrInvalidLanguage)

	bad = draft(line("a", 0, 100, 0))
	assert.ErrorIs(t, bad.ValidateDraft(), invoices.ErrLineQuantityZero)

	tooMany := draft()
	for i := 0; i <= invoices.MaxLines; i++ {
		tooMany.Lines = append(tooMany.Lines, line("a", 1000, 1, 0))
	}
	assert.ErrorIs(t, tooMany.ValidateDraft(), invoices.ErrTooManyLines)
}

func TestFixPaymentText(t *testing.T) {
	inv := issued()
	require.NoError(t, inv.FixPaymentText(" Please pay. "))
	assert.Equal(t, "Please pay.", inv.PaymentText)

	d := draft(line("a", 1000, 100, 0))
	assert.ErrorIs(t, d.FixPaymentText("Please pay."), invoices.ErrNotIssued)
}

func TestOverdue(t *testing.T) {
	inv := draft(line("a", 1000, 1000, 2100))
	assert.False(t, inv.Overdue(day), "a draft is never overdue")

	require.NoError(t, inv.Issue("2026-0001", day))
	assert.False(t, inv.Overdue(day.AddDate(0, 0, 14)), "due today is not overdue yet")
	assert.True(t, inv.Overdue(day.AddDate(0, 0, 15)))
}

func TestZeroRatedLines(t *testing.T) {
	code := "c"
	at := func(rate int, price int64, coded bool) invoices.Line {
		l := invoices.Line{QuantityMilli: 1000, UnitPriceMinor: price, VATRateBasisPoints: rate}
		if coded {
			l.VATCodeID = &code
		}
		return l
	}
	inv := invoices.Invoice{Lines: []invoices.Line{
		at(900, 299, true),
		at(0, 100, true),   // at 0%
		at(900, 50, false), // no code
		at(0, 0, true),     // nothing charged: no VAT either way
		at(0, 0, false),    // a text line
	}}
	assert.Equal(t, 2, inv.ZeroRatedLines(nil))
	assert.Zero(t, invoices.Invoice{Lines: []invoices.Line{at(2100, 1000, true)}}.ZeroRatedLines(nil))
}

func TestZeroRatedLines_LeavesOutCodesZeroRatedOnPurpose(t *testing.T) {
	plain, export := "plain", "export"
	inv := invoices.Invoice{Lines: []invoices.Line{
		{QuantityMilli: 1000, UnitPriceMinor: 100, VATCodeID: &plain},
		{QuantityMilli: 1000, UnitPriceMinor: 100, VATCodeID: &export},
		{QuantityMilli: 1000, UnitPriceMinor: 100}, // no code: VAT was expected
	}}
	assert.Equal(t, 2, inv.ZeroRatedLines(map[string]bool{export: true}))
	assert.Equal(t, 3, inv.ZeroRatedLines(nil))
}
