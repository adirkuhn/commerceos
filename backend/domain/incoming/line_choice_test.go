package incoming_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
)

// readBefore is a draft whose lines the user typed over a first reading,
// so a new reading may not simply replace them.
func readBefore(t *testing.T, lines ...incoming.Line) (*incoming.Document, *incoming.Recognition) {
	t.Helper()
	d := draft(t, incoming.PurchaseInvoice, lines...)
	r := incoming.NewRecognition(*d, day)
	r.ReadAt = &day
	r.Touch(incoming.FieldLines)
	return d, r
}

func linesProposal(lines ...incoming.Line) incoming.Proposal {
	origins := make([]incoming.LineOrigin, len(lines))
	for i := range origins {
		origins[i] = incoming.LineOrigin{Source: "ocr"}
	}
	return incoming.Proposal{
		Reference:        incoming.Propose("F-99", incoming.MarkRead),
		PricesIncludeTax: incoming.Propose(true, incoming.MarkUnsure),
		Lines:            incoming.Propose(lines, incoming.MarkRead),
		Categories:       incoming.MarkMemory,
		Origins:          map[incoming.Field]incoming.Origin{incoming.FieldPrices: {Source: "ocr", Reason: incoming.ReasonTotals}},
		LineOrigins:      origins,
	}
}

func TestApply_OffersOtherLinesReadAgainAsAChoice(t *testing.T) {
	d, r := readBefore(t, line("Old", 1000, 500, 2100))
	p := linesProposal(line("Paper", 2000, 1210, 2100), line("Ink", 1000, 300, 900))

	filled, err := r.Apply(d, p, day)

	require.NoError(t, err)
	assert.NotContains(t, filled, incoming.FieldLines)
	require.Len(t, d.Lines, 1, "the lines are not changed")
	assert.Equal(t, "Old", d.Lines[0].Description)
	assert.False(t, d.PricesIncludeTax, "nor what their prices mean")
	require.NotNil(t, r.LineChoice)
	assert.Equal(t, p.Lines.V, r.LineChoice.Lines)
	assert.Equal(t, p.LineOrigins, r.LineChoice.LineOrigins)
	assert.True(t, r.LineChoice.PricesIncludeTax)
	assert.Equal(t, incoming.MarkRead, r.LineChoice.Marks[incoming.FieldLines])
	assert.Equal(t, incoming.MarkUnsure, r.LineChoice.Marks[incoming.FieldPrices])
	assert.Equal(t, incoming.MarkMemory, r.LineChoice.Marks[incoming.FieldCategories])
	assert.Equal(t, incoming.ReasonTotals, r.LineChoice.Origins[incoming.FieldPrices].Reason)
	assert.Equal(t, int64(2420+300), r.LineChoice.Totals().Gross, "prices incl. VAT: the gross is the lines")
	assert.Equal(t, "INV-17", d.Reference, "other fields keep their rules")
}

func TestApply_NoChoiceWhenThereIsNothingToChoose(t *testing.T) {
	t.Run("the same lines", func(t *testing.T) {
		d, r := readBefore(t, line("Paper", 2000, 1210, 2100))
		same := line("Paper ", 2000, 1210, 900)
		same.VATCodeID = str("other")
		_, err := r.Apply(d, linesProposal(same), day)
		require.NoError(t, err)
		assert.Nil(t, r.LineChoice)
	})
	t.Run("the first reading keeps the lines as before", func(t *testing.T) {
		d := draft(t, incoming.PurchaseInvoice, line("Mine", 1000, 500, 2100))
		r := incoming.NewRecognition(*d, day)
		_, err := r.Apply(d, linesProposal(line("Paper", 1000, 1210, 2100)), day)
		require.NoError(t, err)
		assert.Nil(t, r.LineChoice)
		assert.Equal(t, "Mine", d.Lines[0].Description)
	})
	t.Run("lines the reader may replace are replaced", func(t *testing.T) {
		d := emptyDraft(t, incoming.PurchaseInvoice)
		r := incoming.NewRecognition(*d, day)
		_, err := r.Apply(d, linesProposal(line("Old", 1000, 500, 2100)), day)
		require.NoError(t, err)
		r.ReadAt = &day
		_, err = r.Apply(d, linesProposal(line("Paper", 1000, 1210, 2100)), day)
		require.NoError(t, err)
		assert.Nil(t, r.LineChoice)
		assert.Equal(t, "Paper", d.Lines[0].Description)
	})
	t.Run("a general document", func(t *testing.T) {
		d, r := readBefore(t, line("Old", 1000, 500, 2100))
		require.NoError(t, d.SetKind(incoming.General))
		_, err := r.Apply(d, linesProposal(line("Paper", 1000, 1210, 2100)), day)
		require.NoError(t, err)
		assert.Nil(t, r.LineChoice)
	})
	t.Run("a reading without lines leaves a choice alone", func(t *testing.T) {
		d, r := readBefore(t, line("Old", 1000, 500, 2100))
		_, err := r.Apply(d, linesProposal(line("Paper", 1000, 1210, 2100)), day)
		require.NoError(t, err)
		_, err = r.Apply(d, incoming.Proposal{SupplierID: incoming.Propose("sup-2", incoming.MarkRead)}, day)
		require.NoError(t, err)
		assert.NotNil(t, r.LineChoice, "making a supplier of the reading is no new reading of the lines")
	})
}

func TestLineChoice_GoesWithANewReadingOrTheUsersEdit(t *testing.T) {
	setup := func(t *testing.T) (*incoming.Document, *incoming.Recognition) {
		d, r := readBefore(t, line("Old", 1000, 500, 2100))
		_, err := r.Apply(d, linesProposal(line("Paper", 1000, 1210, 2100)), day)
		require.NoError(t, err)
		require.NotNil(t, r.LineChoice)
		return d, r
	}
	t.Run("a new reading is asked for", func(t *testing.T) {
		_, r := setup(t)
		r.Restart(day)
		assert.Nil(t, r.LineChoice)
	})
	t.Run("a new reading proposes other lines", func(t *testing.T) {
		d, r := setup(t)
		_, err := r.Apply(d, linesProposal(line("Toner", 1000, 990, 2100)), day)
		require.NoError(t, err)
		assert.Equal(t, "Toner", r.LineChoice.Lines[0].Description)
	})
	t.Run("the user edits the lines", func(t *testing.T) {
		d, r := setup(t)
		before := *d
		d.Lines = []incoming.Line{line("Old", 2000, 500, 2100)}
		r.NoteEdits(before, *d)
		assert.Nil(t, r.LineChoice)
	})
	t.Run("the user edits something else", func(t *testing.T) {
		d, r := setup(t)
		before := *d
		d.Reference = "X"
		r.NoteEdits(before, *d)
		assert.NotNil(t, r.LineChoice)
	})
}

func TestUseLineChoice_ReplacesTheLines(t *testing.T) {
	old := line("Paper", 1000, 500, 2100)
	old.LedgerAccountID, old.VATCodeID, old.VATRateBasisPoints = str("acc-mine"), str("vat-mine"), 900
	noCategory := line("Ink", 1000, 100, 2100)
	noCategory.VATCodeID = nil
	d, r := readBefore(t, old, noCategory)
	r.Touch(incoming.FieldPrices)
	r.Touch(incoming.FieldCategories)
	r.LineOrigins = []incoming.LineOrigin{{Category: incoming.FromEarlier, DocumentID: "doc-0"}, {}}
	readInk := line("Ink", 1000, 300, 2100)
	readInk.LedgerAccountID = str("acc-read")
	p := linesProposal(line("Delivery", 1000, 100, 2100), line("paper", 2000, 1210, 2100), readInk)
	p.LineOrigins[2] = incoming.LineOrigin{Source: "ocr", Category: incoming.FromSupplier}
	_, err := r.Apply(d, p, day)
	require.NoError(t, err)
	require.NotNil(t, r.LineChoice)

	require.NoError(t, r.UseLineChoice(d, day))

	require.Len(t, d.Lines, 3)
	assert.Equal(t, int64(1210), d.Lines[1].UnitPriceMinor)
	assert.Equal(t, "acc-mine", *d.Lines[1].LedgerAccountID, "a line with the same description keeps its category")
	assert.Equal(t, "vat-mine", *d.Lines[1].VATCodeID)
	assert.Equal(t, 900, d.Lines[1].VATRateBasisPoints)
	assert.Equal(t, "acc-read", *d.Lines[2].LedgerAccountID, "what the line does not have is the reading's")
	assert.Equal(t, "vat-Ink", *d.Lines[2].VATCodeID)
	assert.True(t, d.PricesIncludeTax)
	assert.Nil(t, r.LineChoice)
	assert.False(t, r.IsTouched(incoming.FieldLines))
	assert.False(t, r.IsTouched(incoming.FieldPrices))
	assert.Equal(t, incoming.MarkRead, r.Marks[incoming.FieldLines])
	assert.Equal(t, incoming.MarkUnsure, r.Marks[incoming.FieldPrices])
	assert.Equal(t, incoming.ReasonTotals, r.Origins[incoming.FieldPrices].Reason)
	assert.NotContains(t, r.Marks, incoming.FieldCategories, "the categories the user picked stay theirs")
	assert.Equal(t, []incoming.LineOrigin{
		{Source: "ocr"},
		{Source: "ocr", Category: incoming.FromEarlier, DocumentID: "doc-0"},
		{Source: "ocr", Category: incoming.FromSupplier},
	}, r.LineOrigins)
}

func TestUseLineChoice_MarksTheCategoriesWhenTheyAreTheReaders(t *testing.T) {
	d, r := readBefore(t, line("Old", 1000, 500, 2100))
	_, err := r.Apply(d, linesProposal(line("Paper", 1000, 1210, 2100)), day)
	require.NoError(t, err)
	require.NoError(t, r.UseLineChoice(d, day))
	assert.Equal(t, incoming.MarkMemory, r.Marks[incoming.FieldCategories])
}

func TestKeepOwnLines_DropsTheChoice(t *testing.T) {
	d := draft(t, incoming.PurchaseInvoice, line("Old", 1000, 500, 2100))
	r := incoming.NewRecognition(*d, day)
	r.ReadAt = &day
	_, err := r.Apply(d, linesProposal(line("Paper", 1000, 1210, 2100)), day)
	require.NoError(t, err)
	require.NotNil(t, r.LineChoice, "lines the reader did not fill are offered, not replaced")

	require.NoError(t, r.KeepOwnLines(day))

	assert.Nil(t, r.LineChoice)
	assert.True(t, r.IsTouched(incoming.FieldLines), "the lines are the user's now")
	assert.Equal(t, "Old", d.Lines[0].Description)
}

func TestLineChoice_RefusedWithoutOneOrOnABookedDocument(t *testing.T) {
	d, r := readBefore(t, line("Old", 1000, 500, 2100))
	assert.ErrorIs(t, r.UseLineChoice(d, day), incoming.ErrNoLineChoice)
	assert.ErrorIs(t, r.KeepOwnLines(day), incoming.ErrNoLineChoice)

	_, err := r.Apply(d, linesProposal(line("Paper", 1000, 1210, 2100)), day)
	require.NoError(t, err)
	require.NoError(t, d.Book(day))
	assert.ErrorIs(t, r.UseLineChoice(d, day), incoming.ErrNotDraft)
}

func TestDropLineChoice(t *testing.T) {
	d, r := readBefore(t, line("Old", 1000, 500, 2100))
	assert.False(t, r.DropLineChoice(day), "nothing to drop")
	_, err := r.Apply(d, linesProposal(line("Paper", 1000, 1210, 2100)), day)
	require.NoError(t, err)
	later := day.AddDate(0, 0, 1)

	assert.True(t, r.DropLineChoice(later))

	assert.Nil(t, r.LineChoice)
	assert.Equal(t, later, r.UpdatedAt)
	assert.True(t, r.IsTouched(incoming.FieldLines), "the rest of the reading stays")
}
