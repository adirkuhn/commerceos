package incoming_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

// withLineChoice is a read draft with the user's lines and a reading's
// other lines waiting for the user.
func withLineChoice(t *testing.T, d readingDeps) incoming.Document {
	t.Helper()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", nil)
	require.NoError(t, err)
	got, err := d.svc(t).Update(shopCtx(), doc.ID, filled())
	require.NoError(t, err)
	rec := incoming.NewRecognition(*got, today)
	rec.Status, rec.ReadAt = incoming.ReadDone, &today
	rec.Touch(incoming.FieldLines)
	rec.LineChoice = &incoming.LineChoice{
		Lines: []incoming.Line{
			{Description: "paper", QuantityMilli: 2000, UnitPriceMinor: 1210, VATCodeID: str("p9"), VATRateBasisPoints: 900},
			{Description: "Ink", QuantityMilli: 1000, UnitPriceMinor: 500, VATCodeID: str("p21"), VATRateBasisPoints: 2100},
		},
		LineOrigins:      []incoming.LineOrigin{{Source: "ocr"}, {Source: "ocr"}},
		PricesIncludeTax: true,
		Marks:            map[incoming.Field]incoming.Mark{incoming.FieldLines: incoming.MarkRead},
	}
	d.recs.recs[doc.ID] = *rec
	d.outbox.Events = nil
	return *got
}

func TestChooseReadLines_UseTheNewReading(t *testing.T) {
	d := newReadingDeps()
	doc := withLineChoice(t, d)

	got, err := d.svc(t).ChooseReadLines(shopCtx(), doc.ID, true)

	require.NoError(t, err)
	require.Len(t, got.Lines, 2)
	assert.Equal(t, int64(1210), got.Lines[0].UnitPriceMinor)
	assert.Equal(t, "acc-office", *got.Lines[0].LedgerAccountID, "the same line keeps its category")
	assert.Equal(t, "p21", *got.Lines[0].VATCodeID, "and its VAT code")
	assert.Equal(t, "Ink", got.Lines[1].Description)
	assert.True(t, got.PricesIncludeTax)
	rec := d.recs.recs[doc.ID]
	assert.Nil(t, rec.LineChoice)
	assert.Equal(t, incoming.MarkRead, rec.Marks[incoming.FieldLines])
	assert.False(t, rec.IsTouched(incoming.FieldLines))
	e, err := d.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, events.IncomingDocumentReadLinesChosen.Subject, e.Subject)
	assert.Equal(t, map[string]any{"use": "reading", "lines": float64(2)}, e.Data())
}

func TestChooseReadLines_KeepMyLines(t *testing.T) {
	d := newReadingDeps()
	doc := withLineChoice(t, d)

	got, err := d.svc(t).ChooseReadLines(shopCtx(), doc.ID, false)

	require.NoError(t, err)
	require.Len(t, got.Lines, 1)
	assert.Equal(t, int64(1000), got.Lines[0].UnitPriceMinor)
	assert.Nil(t, d.recs.recs[doc.ID].LineChoice)
	e, err := d.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"use": "mine", "lines": float64(1)}, e.Data())
}

func TestChooseReadLines_Refusals(t *testing.T) {
	t.Run("nothing to choose", func(t *testing.T) {
		d := newReadingDeps()
		doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", nil)
		require.NoError(t, err)
		_, err = d.svc(t).ChooseReadLines(shopCtx(), doc.ID, true)
		assert.ErrorIs(t, err, incoming.ErrNoLineChoice)
	})
	t.Run("booked", func(t *testing.T) {
		d := newReadingDeps()
		doc := withLineChoice(t, d)
		_, err := d.svc(t).Book(shopCtx(), doc.ID)
		require.NoError(t, err)
		_, err = d.svc(t).ChooseReadLines(shopCtx(), doc.ID, false)
		assert.ErrorIs(t, err, incoming.ErrNotDraft)
	})
	t.Run("reopened after booking", func(t *testing.T) {
		d := newReadingDeps()
		doc := withLineChoice(t, d)
		_, err := d.svc(t).Book(shopCtx(), doc.ID)
		require.NoError(t, err)
		_, err = d.svc(t).Unbook(shopCtx(), doc.ID)
		require.NoError(t, err)
		_, err = d.svc(t).ChooseReadLines(shopCtx(), doc.ID, true)
		assert.ErrorIs(t, err, incoming.ErrNoLineChoice, "booking dropped it for good")
	})
	t.Run("reading off", func(t *testing.T) {
		d := newReadingDeps()
		_, err := d.deps.svc(t).ChooseReadLines(shopCtx(), "x", true)
		assert.ErrorIs(t, err, incoming.ErrReadingOff)
	})
	t.Run("an edit of the lines drops it", func(t *testing.T) {
		d := newReadingDeps()
		doc := withLineChoice(t, d)
		in := filled()
		in.Lines[0].QuantityMilli = 3000
		_, err := d.svc(t).Update(shopCtx(), doc.ID, in)
		require.NoError(t, err)
		_, err = d.svc(t).ChooseReadLines(shopCtx(), doc.ID, true)
		assert.ErrorIs(t, err, incoming.ErrNoLineChoice)
	})
}

// A choice is about a draft's lines: booking ends it, along with the draft.
func TestBook_DropsTheLineChoice(t *testing.T) {
	d := newReadingDeps()
	doc := withLineChoice(t, d)
	rec := d.recs.recs[doc.ID]

	_, err := d.svc(t).Book(shopCtx(), doc.ID)

	require.NoError(t, err)
	got := d.recs.recs[doc.ID]
	assert.Nil(t, got.LineChoice)
	assert.Equal(t, rec.Touched, got.Touched, "the rest of the reading stays")
	assert.Equal(t, today, got.UpdatedAt)
}

func TestBook_LeavesARecognitionWithoutChoiceAlone(t *testing.T) {
	d := newReadingDeps()
	doc := withLineChoice(t, d)
	rec := d.recs.recs[doc.ID]
	rec.LineChoice, rec.UpdatedAt = nil, today.AddDate(0, 0, -5)
	d.recs.recs[doc.ID] = rec

	_, err := d.svc(t).Book(shopCtx(), doc.ID)

	require.NoError(t, err)
	assert.Equal(t, today.AddDate(0, 0, -5), d.recs.recs[doc.ID].UpdatedAt, "not saved again")
}
