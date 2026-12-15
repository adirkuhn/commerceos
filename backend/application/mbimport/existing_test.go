package mbimport_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmb "github.com/adirkuhn/commerceos/application/mbimport"
)

// A purchase that is a document already here (the same file uploaded or
// mailed before, or the same supplier, number and total) is linked to it,
// not stored again; the import's link points at it.
func TestRunDue_links_a_purchase_stored_already(t *testing.T) {
	f := setUp(t)
	f.reader.records["documents/purchase_invoices"][0] = strings.Replace(f.reader.records["documents/purchase_invoices"][0],
		`"payments": []`, `"total_price_incl_tax": "121.0", "payments": [{"id": 3, "payment_date": "2026-02-04", "price": "121"}]`, 1)
	f.shop.stored = map[string]storedDoc{"INV-9": {id: "here-1", linked: appmb.LinkedPurchase{Booked: true}}}
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	assert.Empty(t, f.shop.purchases, "not stored twice")
	assert.Equal(t, []string{"100/40/12100"}, f.shop.lookups)
	assert.Equal(t, []string{"here-1"}, f.shop.linked)
	assert.Equal(t, "here-1", f.store.links["100/purchase/40"])
	assert.Contains(t, f.shop.payments, "here-1:2026-02-04:12100", "its payment comes in on the document here")
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	assert.Zero(t, st.ProblemCount, "a note, not a problem")
}

// A document here with payments of its own does not take the import's:
// it is never paid twice.
func TestRunDue_a_linked_purchase_paid_here_takes_no_payments(t *testing.T) {
	f := setUp(t)
	f.reader.records["documents/purchase_invoices"][0] = strings.Replace(f.reader.records["documents/purchase_invoices"][0],
		`"payments": []`, `"payments": [{"id": 3, "payment_date": "2026-02-04", "price": "121"}]`, 1)
	f.shop.stored = map[string]storedDoc{"INV-9": {id: "here-1", linked: appmb.LinkedPurchase{Booked: true, Payments: true}}}
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	assert.Equal(t, []string{"100/40/?"}, f.shop.lookups, "no total in the record")
	for _, p := range f.shop.payments {
		assert.NotContains(t, p, "here-1")
	}
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	var msgs []string
	for _, n := range st.Problems {
		msgs = append(msgs, n.Message)
	}
	assert.Contains(t, strings.Join(msgs, "|"), "linked to it, not stored again; it has payments here already")
}
