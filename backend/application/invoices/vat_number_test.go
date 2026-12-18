package invoices_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// A VAT number typed on an invoice is stored normalised.
func TestCreateDraft_storesTheBillToVATNumberNormalised(t *testing.T) {
	d := newDeps()

	inv, err := d.service(t).CreateDraft(shopCtx(), appinvoices.DraftInput{BillTo: &invoices.BillTo{Name: "Example Shop B.V.", VATNumber: " nl 1234.56.789.b01 "}})

	require.NoError(t, err)
	assert.Equal(t, "NL123456789B01", inv.BillTo.VATNumber)
}
