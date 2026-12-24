package invoices_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

func TestLinesChanged(t *testing.T) {
	saved := []invoices.Line{copied("Product A", 2, 2000, 180, 900, false), copied("Shipping", 1, 500, 45, 900, false)}
	same := func() []invoices.Line {
		out := make([]invoices.Line, len(saved))
		for i, l := range saved {
			l.ID = "saved-" + l.Description
			out[i] = l
		}
		return out
	}
	assert.False(t, invoices.LinesChanged(saved, same()), "saved again as it was")

	reworded := same()
	reworded[0].Description = "Product A, roasted"
	assert.True(t, invoices.LinesChanged(saved, reworded))

	repriced := same()
	repriced[1] = invoices.KeepCopied(saved[1], invoices.Line{Description: "Shipping", QuantityMilli: 1000, UnitPriceMinor: 400, VATCodeID: ptr("vat")})
	assert.True(t, invoices.LinesChanged(saved, repriced), "an amount typed in")

	assert.True(t, invoices.LinesChanged(saved, same()[:1]), "a line removed")
	assert.True(t, invoices.LinesChanged(saved, append(same(), line("Gift wrap", 1000, 250, 2100))), "a line added")

	recoded := same()
	recoded[0].VATCodeID = ptr("other")
	assert.True(t, invoices.LinesChanged(saved, recoded))
}

func TestRefreshableFromOrder(t *testing.T) {
	draft := invoices.Invoice{Status: invoices.Draft, SalesOrderID: ptr("order-1")}
	assert.True(t, draft.RefreshableFromOrder())

	edited := draft
	edited.LinesEdited = true
	assert.False(t, edited.RefreshableFromOrder(), "it says what the shop typed")

	reopened := draft
	reopened.Number = "2026-0007"
	assert.False(t, reopened.RefreshableFromOrder(), "issued once: it was sent with these lines")

	issuedOne := draft
	issuedOne.Status = invoices.Issued
	assert.False(t, issuedOne.RefreshableFromOrder())

	noOrder := draft
	noOrder.SalesOrderID = nil
	assert.False(t, noOrder.RefreshableFromOrder())

	external := draft
	external.External = true
	assert.False(t, external.RefreshableFromOrder())
}
