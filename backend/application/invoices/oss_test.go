package invoices_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

type ossOn bool

func (o ossOn) OSSFor(context.Context) (string, bool, error) { return "NL", bool(o), nil }

func ossDraft(t *testing.T, on bool, country, vatNumber string) *invoices.Invoice {
	t.Helper()
	d := newDeps()
	inv, err := d.service(t).WithOSS(ossOn(on)).CreateDraft(shopCtx(), appinvoices.DraftInput{
		BillTo: &invoices.BillTo{Name: "Jan Voorbeeld", Country: country, VATNumber: vatNumber},
		Lines: []appinvoices.LineInput{coffee(), {Description: "Mug", QuantityMilli: 1000, UnitPriceMinor: 900, VATCodeID: str("sales_high")},
			{Description: "Export", QuantityMilli: 1000, UnitPriceMinor: 100, VATCodeID: str("sales_zero")}},
	})
	require.NoError(t, err)
	return inv
}

func TestOSS_consumer_in_another_EU_country_pays_their_rate(t *testing.T) {
	inv := ossDraft(t, true, "DE", "")
	assert.Equal(t, "oss_de_reduced", *inv.Lines[0].VATCodeID)
	assert.Equal(t, 700, inv.Lines[0].VATRateBasisPoints)
	assert.Equal(t, "oss_de_standard", *inv.Lines[1].VATCodeID)
	assert.Equal(t, 1900, inv.Lines[1].VATRateBasisPoints)
	assert.Equal(t, "sales_zero", *inv.Lines[2].VATCodeID, "a code without a rate tier stays")
}

func TestOSS_not_for_businesses_home_customers_or_below_the_threshold(t *testing.T) {
	assert.Equal(t, "sales_low", *ossDraft(t, true, "DE", "DE123456789").Lines[0].VATCodeID)
	assert.Equal(t, "sales_low", *ossDraft(t, true, "NL", "").Lines[0].VATCodeID)
	assert.Equal(t, "sales_low", *ossDraft(t, false, "DE", "").Lines[0].VATCodeID)
	assert.Equal(t, "sales_low", *ossDraft(t, true, "US", "").Lines[0].VATCodeID)
}

func TestOSS_lines_move_back_when_the_customer_does(t *testing.T) {
	d := newDeps()
	svc := d.service(t).WithOSS(ossOn(true))
	inv, err := svc.CreateDraft(shopCtx(), appinvoices.DraftInput{
		BillTo: &invoices.BillTo{Name: "Jan Voorbeeld", Country: "NL"},
		Lines:  []appinvoices.LineInput{{Description: "Mug", QuantityMilli: 1000, UnitPriceMinor: 900, VATCodeID: str("oss_be_standard")}},
	})
	require.NoError(t, err)
	assert.Equal(t, "sales_high", *inv.Lines[0].VATCodeID)
	assert.Equal(t, 2100, inv.Lines[0].VATRateBasisPoints)
}

// ossCounted fails the test when asked: a recorded (external) invoice
// keeps the VAT it was sent with, so it never needs the OSS state.
type ossCounted struct{ calls *int }

func (o ossCounted) OSSFor(context.Context) (string, bool, error) {
	*o.calls++
	return "NL", true, nil
}

func TestOSS_external_invoices_keep_their_VAT(t *testing.T) {
	d := newDeps()
	calls := 0
	svc := d.service(t).WithOSS(ossCounted{&calls})
	in := externalInput()
	in.Draft.CustomerID = nil
	in.Draft.BillTo = &invoices.BillTo{Name: "Jan Voorbeeld", Country: "DE"}
	in.Draft.Lines = []appinvoices.LineInput{{Description: "Mug", QuantityMilli: 1000, UnitPriceMinor: 900, VATCodeID: str("sales_high")}}
	inv, err := svc.RecordExternal(shopCtx(), in, nil)
	require.NoError(t, err)
	assert.Equal(t, "sales_high", *inv.Lines[0].VATCodeID, "an imported invoice keeps its VAT")
	assert.Equal(t, 2100, inv.Lines[0].VATRateBasisPoints)
	assert.Zero(t, calls, "recording an external invoice must not ask for the OSS state")
}
