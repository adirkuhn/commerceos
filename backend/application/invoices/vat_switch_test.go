package invoices_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

// #340: switching "prices include VAT" never changes a copied line's
// amounts, however often, whether the editor sends the prices it loaded or
// the ones saved since.

// withLineIDs stores inv with ids on its lines, as the database gives them.
func (d deps) withLineIDs(inv *invoices.Invoice) *invoices.Invoice {
	for i := range inv.Lines {
		inv.Lines[i].ID = inv.ID + "-line-" + string(rune('a'+i))
	}
	d.repo.byID[inv.ID] = *inv
	return inv
}

func switchFourTimes(t *testing.T, d deps, inv *invoices.Invoice, reload bool, wantGross int64) *invoices.Invoice {
	t.Helper()
	in := draftInputOf(*inv)
	for i, on := range []bool{!inv.PricesIncludeTax, inv.PricesIncludeTax, !inv.PricesIncludeTax, inv.PricesIncludeTax} {
		in.PricesIncludeTax = on
		got, err := d.service(t).UpdateDraft(shopCtx(), inv.ID, in)
		require.NoError(t, err)
		line := got.Lines[4]
		require.True(t, line.Copied(), "switch %d", i+1)
		assert.Equal(t, 913*sign(line.QuantityMilli), *line.NetMinor, "switch %d", i+1)
		assert.Equal(t, 82*sign(line.QuantityMilli), *line.VATMinor, "switch %d", i+1)
		assert.Equal(t, wantGross, got.Totals().Gross, "switch %d", i+1)
		if reload {
			in = draftInputOf(*got)
		}
		inv = got
	}
	return inv
}

func sign(n int64) int64 {
	if n < 0 {
		return -1
	}
	return 1
}

func TestUpdateDraft_SwitchingVATOnAndOffKeepsCopiedAmounts(t *testing.T) {
	for name, reload := range map[string]bool{"editor not reloaded": false, "reloaded each time": true} {
		t.Run(name, func(t *testing.T) {
			d := webshopOrder()
			inv, err := d.service(t).FromOrder(shopCtx(), "order-1")
			require.NoError(t, err)

			switchFourTimes(t, d, d.withLineIDs(inv), reload, 7724)
		})
	}
}

func TestUpdateDraft_SwitchingVATOnACreditNoteKeepsItsAmounts(t *testing.T) {
	d := webshopOrder()
	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	_, err = d.service(t).Issue(shopCtx(), inv.ID)
	require.NoError(t, err)
	note, err := d.service(t).CreateCreditNote(shopCtx(), inv.ID)
	require.NoError(t, err)

	switchFourTimes(t, d, d.withLineIDs(note), false, -7724)
}

func TestIssue_AfterSwitchingVATIssuesTheTotalFromBefore(t *testing.T) {
	d := webshopOrder()
	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")
	require.NoError(t, err)
	switched := switchFourTimes(t, d, d.withLineIDs(inv), false, 7724)

	issued, err := d.service(t).Issue(shopCtx(), switched.ID)

	require.NoError(t, err)
	assert.Equal(t, int64(7724), issued.Totals().Gross)
}

func TestUpdateDraft_AnEditAfterSwitchingVATIsWorkedOutAgain(t *testing.T) {
	edits := map[string]func(l *appinvoices.LineInput){
		"unit price": func(l *appinvoices.LineInput) { l.UnitPriceMinor = 200 },
		"quantity":   func(l *appinvoices.LineInput) { l.QuantityMilli = 4000 },
		"VAT code":   func(l *appinvoices.LineInput) { l.VATCodeID = str("sales_high") },
	}
	for name, edit := range edits {
		t.Run(name, func(t *testing.T) {
			d := webshopOrder()
			inv, err := d.service(t).FromOrder(shopCtx(), "order-1")
			require.NoError(t, err)
			switched := switchFourTimes(t, d, d.withLineIDs(inv), false, 7724)
			in := draftInputOf(*switched)
			edit(&in.Lines[4])

			got, err := d.service(t).UpdateDraft(shopCtx(), switched.ID, in)

			require.NoError(t, err)
			assert.False(t, got.Lines[4].Copied(), "edited by hand: worked out again")
		})
	}
}
