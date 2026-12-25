package invoices_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

// importedCoffee is an invoice imported before #301 (made-up): 4 x 1.36
// incl. 9% as the price rounded to the cent, 5.44, where the
// bookkeeping charged 4 x 1.3625 = 5.45 (net 5.00, VAT 0.45), paid 5.45.
func importedCoffee() invoices.Invoice {
	due := time.Date(2026, 2, 15, 0, 0, 0, 0, time.UTC)
	return invoices.Invoice{ID: "inv-1", Number: "MB-0001", Status: invoices.Issued, External: true, PricesIncludeTax: true, Currency: "EUR",
		DueDate:  &due,
		Lines:    []invoices.Line{{ID: "l1", Description: "Coffee", QuantityMilli: 4000, UnitPriceMinor: 136, VATCodeID: ptr("low"), VATRateBasisPoints: 900}},
		Payments: []invoices.Payment{{ID: "p1", AmountMinor: 545, PaidOn: time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC)}}}
}

func TestInvoice_ChargedAsTakesTheAmountsChargedOnACopy(t *testing.T) {
	inv := importedCoffee()
	require.Equal(t, int64(544), inv.Totals().Gross, "the fixture: a cent short")

	got, err := inv.ChargedAs([]invoices.LineCharge{{Net: 500, VAT: 45}})
	require.NoError(t, err)

	assert.Equal(t, int64(545), got.Totals().Gross)
	assert.Equal(t, int64(500), got.Totals().Net)
	assert.Equal(t, int64(45), got.Totals().VAT)
	assert.Equal(t, "1.3625", invoices.DecimalE4(got.Lines[0].UnitPriceE4(true)), "the unit price shown with its decimals")
	assert.Equal(t, "l1", got.Lines[0].ID, "the same line")
	assert.Equal(t, "Coffee", got.Lines[0].Description)
	assert.Equal(t, int64(4000), got.Lines[0].QuantityMilli)
	assert.Equal(t, invoices.StatePaid, got.Settlement(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)).State)
	assert.Nil(t, inv.Lines[0].NetMinor, "the invoice itself is unchanged")
	assert.True(t, invoices.TotalsDiffer(inv.Totals(), got.Totals()))
	assert.False(t, invoices.TotalsDiffer(got.Totals(), got.Totals()))
}

func TestInvoice_ChargedAsRefusesWhatIsNotAnImportedInvoiceOrOtherLines(t *testing.T) {
	inv := importedCoffee()
	_, err := inv.ChargedAs([]invoices.LineCharge{{Net: 500, VAT: 45}, {Net: 1, VAT: 0}})
	assert.ErrorIs(t, err, invoices.ErrImportLinesChanged)

	own := importedCoffee()
	own.External = false
	_, err = own.ChargedAs([]invoices.LineCharge{{Net: 500, VAT: 45}})
	assert.ErrorIs(t, err, invoices.ErrImportNotCorrectable, "an invoice made here is never touched")

	draft := importedCoffee()
	draft.Status = invoices.Draft
	_, err = draft.ChargedAs([]invoices.LineCharge{{Net: 500, VAT: 45}})
	assert.ErrorIs(t, err, invoices.ErrImportNotCorrectable)
}

func TestTotalsDiffer_NetOrVATAlone(t *testing.T) {
	a := invoices.Totals{Net: 500, VAT: 45, Gross: 545}
	assert.True(t, invoices.TotalsDiffer(a, invoices.Totals{Net: 501, VAT: 44, Gross: 545}), "the same total, other net and VAT")
	assert.False(t, invoices.TotalsDiffer(a, invoices.Totals{Net: 500, VAT: 45, Gross: 545}))
}

// An invoice imported paid in part stays open for what is really left.
func TestInvoice_ChargedAsKeepsAPartPaymentOpen(t *testing.T) {
	inv := importedCoffee()
	inv.Payments[0].AmountMinor = 300
	got, err := inv.ChargedAs([]invoices.LineCharge{{Net: 500, VAT: 45}})
	require.NoError(t, err)
	assert.Equal(t, int64(245), got.Settlement(time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)).Balance)
}

// No reminder goes out for an invoice recorded from elsewhere (all the
// bookkeeping import's sales are), so one open by the cent of #301 is
// never reminded of.
func TestInvoice_NoReminderForAnImportedInvoiceOpenByACent(t *testing.T) {
	inv := importedCoffee()
	inv.Payments[0].AmountMinor = 544
	got, err := inv.ChargedAs([]invoices.LineCharge{{Net: 500, VAT: 45}})
	require.NoError(t, err)
	later := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	require.Equal(t, int64(1), got.Settlement(later).Balance)
	assert.ErrorIs(t, got.CanRemind(later), invoices.ErrExternalNotHere)
	assert.False(t, got.ReminderDue(later, invoices.ReminderSchedule{Max: 3, FirstAfterDays: 1, RepeatDays: 7}, nil, "shop@example.com"))
}

func TestInvoice_MayBeOffByRounding(t *testing.T) {
	today := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	assert.True(t, importedCoffee().MayBeOffByRounding(today), "4 x a price rounded to the cent")

	one := importedCoffee()
	one.Lines[0].QuantityMilli, one.Lines[0].UnitPriceMinor = 1000, 545
	assert.False(t, one.MayBeOffByRounding(today), "one at its price, paid: nothing to round")
	one.Payments[0].AmountMinor = 546
	assert.True(t, one.MayBeOffByRounding(today), "a cent paid too much")

	fixed, err := importedCoffee().ChargedAs([]invoices.LineCharge{{Net: 500, VAT: 45}})
	require.NoError(t, err)
	fixed.Payments = nil
	assert.False(t, fixed.MayBeOffByRounding(today), "the amounts charged, open or not")
}
