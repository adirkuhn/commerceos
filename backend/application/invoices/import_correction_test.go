package invoices_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// The correction of invoices the bookkeeping import brought in with a
// unit price rounded to the cent (#301).

type bookedOn map[string]time.Time

func (b bookedOn) BookedOn(_ context.Context, sources []string) ([]time.Time, error) {
	var out []time.Time
	for _, s := range sources {
		if d, ok := b[s]; ok {
			out = append(out, d)
		}
	}
	return out, nil
}

type importFixSetup struct {
	d      deps
	booked bookedOn
	lock   periods.Lock
}

// newImportFix has the made-up imported invoice: 4 x 1.36 incl. 9%
// (5.44), charged 5.45 in the bookkeeping and paid so; and an invoice
// made here.
func newImportFix(t *testing.T) *importFixSetup {
	t.Helper()
	d := newDeps()
	issued := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	due := issued.AddDate(0, 0, 14)
	d.repo.byID["inv-mb"] = invoices.Invoice{ID: "inv-mb", TenantID: tenantID, Number: "MB-0001", Status: invoices.Issued, External: true,
		PricesIncludeTax: true, Currency: "EUR", IssueDate: &issued, DueDate: &due,
		Lines: []invoices.Line{{ID: "l1", Description: "Coffee", QuantityMilli: 4000, UnitPriceMinor: 136, VATCodeID: str("sales_low"), VATRateBasisPoints: 900}}}
	d.repo.payments["inv-mb"] = []invoices.Payment{{ID: "pay-1", InvoiceID: "inv-mb", PaidOn: issued.AddDate(0, 0, 9), AmountMinor: 545}}
	own := d.repo.byID["inv-mb"]
	own.ID, own.External, own.Number = "inv-own", false, "2026-0001"
	d.repo.byID["inv-own"] = own
	return &importFixSetup{d: d, booked: bookedOn{}}
}

func (r *importFixSetup) service(t *testing.T) *appinvoices.Service {
	return appinvoices.NewService(newMockGormDBTimes(t, 10), r.d.repo, r.d.customers, r.d.orders, dutchCodes(), dutchShop(), r.d.outbox).
		WithClock(func() time.Time { return today }).
		WithImportCorrection(appinvoices.ImportCorrection{Bookings: r.booked, Locks: fakeLocks(r.lock)})
}

func TestImportedSales_ReadsOnlyIssuedInvoicesRecordedFromElsewhere(t *testing.T) {
	r := newImportFix(t)
	r.lock = periods.Lock{VATTo: ptrTime(time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC))}
	got, err := r.service(t).ImportedSales(shopCtx(), []string{"inv-mb", "inv-own", "gone"})
	require.NoError(t, err)
	require.Len(t, got, 1, "the invoice made here is never one")
	assert.Equal(t, "inv-mb", got[0].Invoice.ID)
	assert.True(t, got[0].Filed, "issued in a filed VAT period")
	assert.Len(t, got[0].Invoice.Payments, 1)
}

func TestImportedSales_FiledByItsEntry(t *testing.T) {
	r := newImportFix(t)
	r.lock = periods.Lock{YearsTo: ptrTime(time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC))}
	got, err := r.service(t).ImportedSales(shopCtx(), []string{"inv-mb"})
	require.NoError(t, err)
	assert.False(t, got[0].Filed)

	r.booked["sales_invoice:inv-mb"] = time.Date(2025, 12, 30, 0, 0, 0, 0, time.UTC)
	got, err = r.service(t).ImportedSales(shopCtx(), []string{"inv-mb"})
	require.NoError(t, err)
	assert.True(t, got[0].Filed, "booked in the closed year")
}

func TestCorrectImportedSale_InPlaceThenNothingMore(t *testing.T) {
	r := newImportFix(t)
	svc := r.service(t)

	got, err := svc.CorrectImportedSale(shopCtx(), "inv-mb", []invoices.LineCharge{{Net: 500, VAT: 45}}, appinvoices.CorrectedFromBookkeeping)
	require.NoError(t, err)
	assert.True(t, got.Changed)
	assert.Equal(t, int64(544), got.Before.Gross)
	assert.Equal(t, int64(545), got.After.Gross)
	inv := r.d.repo.byID["inv-mb"]
	assert.Equal(t, "MB-0001", inv.Number, "the same invoice")
	assert.Equal(t, int64(545), inv.Totals().Gross)
	assert.Equal(t, "l1", inv.Lines[0].ID)
	paid, _ := r.d.repo.Get(context.Background(), "inv-mb")
	assert.Equal(t, invoices.StatePaid, paid.Settlement(today).State, "paid in full: no cent open or paid too much")
	assert.Len(t, paid.Payments, 1, "its payment stays")
	ev, err := r.d.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "invoices.invoice.import_corrected", ev.Subject)
	data := ev.Payload["data"].(map[string]any)
	assert.EqualValues(t, 544, data["gross_before_minor_units"])
	assert.EqualValues(t, 545, data["gross_minor_units"])
	assert.Equal(t, "bookkeeping", data["source"])

	again, err := svc.CorrectImportedSale(shopCtx(), "inv-mb", []invoices.LineCharge{{Net: 500, VAT: 45}}, appinvoices.CorrectedFromBookkeeping)
	require.NoError(t, err)
	assert.False(t, again.Changed, "run twice: nothing more")
	assert.Len(t, r.d.outbox.Events, 1)
}

func TestCorrectImportedSale_PartlyPaidStaysOpenForTheRightAmount(t *testing.T) {
	r := newImportFix(t)
	r.d.repo.payments["inv-mb"][0].AmountMinor = 300
	_, err := r.service(t).CorrectImportedSale(shopCtx(), "inv-mb", []invoices.LineCharge{{Net: 500, VAT: 45}}, appinvoices.CorrectedFromTyped)
	require.NoError(t, err)
	inv, _ := r.d.repo.Get(context.Background(), "inv-mb")
	assert.Equal(t, int64(245), inv.Settlement(today).Balance)
}

func TestCorrectImportedSale_Refuses(t *testing.T) {
	r := newImportFix(t)
	r.lock = periods.Lock{VATTo: ptrTime(time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC))}
	svc := r.service(t)
	charges := []invoices.LineCharge{{Net: 500, VAT: 45}}

	_, err := svc.CorrectImportedSale(shopCtx(), "inv-mb", charges, appinvoices.CorrectedFromBookkeeping)
	assert.ErrorIs(t, err, invoices.ErrImportPeriodFiled, "a filed period is never changed")
	_, err = svc.CorrectImportedSale(shopCtx(), "inv-own", charges, appinvoices.CorrectedFromBookkeeping)
	assert.ErrorIs(t, err, invoices.ErrImportNotCorrectable)
	_, err = svc.CorrectImportedSale(shopCtx(), "inv-mb", append(charges, charges...), appinvoices.CorrectedFromBookkeeping)
	assert.ErrorIs(t, err, invoices.ErrImportLinesChanged)
	_, err = svc.CorrectImportedSale(shopCtx(), "gone", charges, appinvoices.CorrectedFromBookkeeping)
	assert.ErrorIs(t, err, invoices.ErrNotFound)
	assert.Equal(t, int64(544), r.d.repo.byID["inv-mb"].Totals().Gross)
	assert.Empty(t, r.d.outbox.Events)
}

func TestImportCorrection_Off(t *testing.T) {
	d := newDeps()
	svc := appinvoices.NewService(newMockGormDB(t), d.repo, d.customers, d.orders, dutchCodes(), dutchShop(), d.outbox)
	_, err := svc.ImportedSales(shopCtx(), nil)
	assert.ErrorIs(t, err, appinvoices.ErrImportCorrectionOff)
	_, err = svc.CorrectImportedSale(shopCtx(), "x", nil, "")
	assert.ErrorIs(t, err, appinvoices.ErrImportCorrectionOff)
}

type failingBookings struct{}

func (failingBookings) BookedOn(context.Context, []string) ([]time.Time, error) {
	return nil, errors.New("database down")
}

func TestImportCorrection_ReadErrors(t *testing.T) {
	r := newImportFix(t)
	svc := appinvoices.NewService(newMockGormDBTimes(t, 4), r.d.repo, r.d.customers, r.d.orders, dutchCodes(), dutchShop(), r.d.outbox).
		WithImportCorrection(appinvoices.ImportCorrection{Bookings: failingBookings{}, Locks: fakeLocks(r.lock)})
	_, err := svc.ImportedSales(shopCtx(), []string{"inv-mb"})
	assert.ErrorContains(t, err, "database down")
	_, err = svc.CorrectImportedSale(shopCtx(), "inv-mb", []invoices.LineCharge{{Net: 500, VAT: 45}}, "")
	assert.ErrorContains(t, err, "database down")
}

func ptrTime(t time.Time) *time.Time { return &t }
