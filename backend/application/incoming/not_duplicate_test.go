package incoming_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

// twoCopies is a booked document and a draft of the same file: a pair
// suspected of being one stored twice.
func twoCopies(t *testing.T) (deps, *memDedupe, *appincoming.Service, *incoming.Document, *incoming.Document) {
	t.Helper()
	d := newDeps()
	m := d.dedupe(t)
	svc := withDedupe(m)
	a := bookedWith(t, d, svc, pdf)
	b, err := svc.Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "copy.pdf", Data: pdf}})
	require.NoError(t, err)
	return d, m, svc, a, b
}

func TestMarkNotDuplicate_ThePairIsNoLongerSuspected(t *testing.T) {
	d, m, svc, a, b := twoCopies(t)
	other, err := svc.Duplicates(shopCtx(), b.ID)
	require.NoError(t, err)
	require.Len(t, other, 1, "suspected before")

	require.NoError(t, svc.MarkNotDuplicate(shopCtx(), b.ID, a.ID))

	assert.True(t, m.apart[dedupe.EntityIncomingDocument].Has(a.ID, b.ID))
	pairs, err := svc.SuspectedDuplicates(shopCtx())
	require.NoError(t, err)
	assert.Empty(t, pairs)
	other, err = svc.Duplicates(shopCtx(), b.ID)
	require.NoError(t, err)
	assert.Empty(t, other, "the document's own warning goes too")
	other, err = svc.Duplicates(shopCtx(), a.ID)
	require.NoError(t, err)
	assert.Empty(t, other)
	listed, err := svc.List(shopCtx(), incoming.Filter{}, incoming.StateNone)
	require.NoError(t, err)
	for _, l := range listed {
		assert.False(t, l.PossibleDuplicate, "nor is it marked in the list")
	}
	e := eventsOf(d, events.IncomingDocumentMarkedNotDuplicate)
	require.Len(t, e, 1)
	assert.Equal(t, b.ID, e[0].EntityID)
	assert.Equal(t, a.ID, e[0].Data["other_id"])
}

func TestMarkNotDuplicate_OtherPairsAreStillSuspected(t *testing.T) {
	_, _, svc, a, b := twoCopies(t)
	c, err := svc.Create(shopCtx(), incoming.PurchaseInvoice, "", []appincoming.Upload{{Name: "third.pdf", Data: pdf}})
	require.NoError(t, err)

	require.NoError(t, svc.MarkNotDuplicate(shopCtx(), a.ID, b.ID))

	pairs, err := svc.SuspectedDuplicates(shopCtx())
	require.NoError(t, err)
	for _, p := range pairs {
		assert.NotEqual(t, dedupe.PairOf(a.ID, b.ID), dedupe.PairOf(p.Keep.ID, p.Drop.ID))
	}
	assert.NotEmpty(t, pairs, "c is still a copy of both")
	other, err := svc.Duplicates(shopCtx(), c.ID)
	require.NoError(t, err)
	assert.Len(t, other, 2)
}

func TestMarkNotDuplicate_Refusals(t *testing.T) {
	_, _, svc, a, _ := twoCopies(t)

	assert.ErrorIs(t, svc.MarkNotDuplicate(shopCtx(), a.ID, a.ID), dedupe.ErrNotDuplicateSame)
	assert.ErrorIs(t, svc.MarkNotDuplicate(shopCtx(), a.ID, "doc-404"), incoming.ErrNotFound)
}
