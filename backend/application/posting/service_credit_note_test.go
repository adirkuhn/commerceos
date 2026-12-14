package posting_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/posting"
)

// A credit note is typed in positive and booked the other way round: the
// cost and the purchase VAT are credited, the creditors debited. Money
// the supplier pays back (a negative payment) clears the creditors.
func TestSync_creditNoteIsBookedReversed(t *testing.T) {
	f := setUp(t)
	d := day
	f.docs.documents["doc-1"] = &incoming.Document{ID: "doc-1", Kind: incoming.CreditNote, Status: incoming.Booked, SupplierID: ptr("sup"),
		Reference: "NC-1", DocumentDate: &d, Currency: "EUR",
		Lines: []incoming.Line{{Description: "returned", QuantityMilli: 1000, UnitPriceMinor: 50000, VATCodeID: ptr("in-high"),
			VATRateBasisPoints: 2100, LedgerAccountID: ptr("rent")}},
		Payments: []incoming.Payment{{ID: "pay-1", DocumentID: "doc-1", PaidOn: day, AmountMinor: -60500}}}
	f.index.owners["pay-1"] = "doc-1"

	require.NoError(t, f.svc.Sync(shopCtx(), posting.IncomingDocument, "doc-1"))
	require.NoError(t, f.svc.Sync(shopCtx(), posting.IncomingPayment, "pay-1"))
	require.Len(t, f.books.entries, 2)
	lines := func(i int) []string {
		var out []string
		for _, l := range f.books.entries[i].Lines {
			out = append(out, fmt.Sprintf("%s %d", l.AccountID, l.AmountMinor))
		}
		return out
	}
	doc := lines(0)
	require.Len(t, doc, 3)
	assert.Equal(t, "rent -50000", doc[0])
	assert.Contains(t, doc[1], " -10500", "purchase VAT credited")
	assert.Equal(t, "id-creditors 60500", doc[2])
	assert.Equal(t, ptr("sup"), f.books.entries[0].Lines[2].SupplierID)
	assert.ElementsMatch(t, []string{"id-suspense 60500", "id-creditors -60500"}, lines(1))
}
