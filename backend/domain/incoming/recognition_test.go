package incoming_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
)

func emptyDraft(t *testing.T, kind incoming.Kind) *incoming.Document {
	t.Helper()
	d, err := incoming.New("tenant-1", kind, "EUR", day)
	require.NoError(t, err)
	d.ID = "doc-1"
	return d
}

func fullProposal() incoming.Proposal {
	return incoming.Proposal{
		Kind:             incoming.Propose(incoming.Receipt, incoming.MarkUnsure),
		SupplierID:       incoming.Propose("sup-9", incoming.MarkRead),
		Reference:        incoming.Propose("F-17", incoming.MarkRead),
		DocumentDate:     incoming.Propose(day, incoming.MarkRead),
		DueDate:          incoming.Propose(day.AddDate(0, 0, 30), incoming.MarkMemory),
		Currency:         incoming.Propose("USD", incoming.MarkRead),
		PricesIncludeTax: incoming.Propose(true, incoming.MarkUnsure),
		Lines:            incoming.Propose([]incoming.Line{line("Paper", 1000, 1210, 2100)}, incoming.MarkRead),
		Categories:       incoming.MarkMemory,
	}
}

func TestApply_FillsAnUntouchedDraft(t *testing.T) {
	d := emptyDraft(t, incoming.PurchaseInvoice)
	r := incoming.NewRecognition(*d, day)

	filled, err := r.Apply(d, fullProposal(), day)

	require.NoError(t, err)
	assert.Len(t, filled, 9)
	assert.Equal(t, incoming.Receipt, d.Kind)
	assert.Equal(t, "sup-9", *d.SupplierID)
	assert.Equal(t, "F-17", d.Reference)
	assert.Equal(t, day.AddDate(0, 0, 30), *d.DueDate)
	assert.Equal(t, "USD", d.Currency)
	assert.True(t, d.PricesIncludeTax)
	assert.Len(t, d.Lines, 1)
	assert.Equal(t, incoming.MarkUnsure, r.Marks[incoming.FieldKind])
	assert.Equal(t, incoming.MarkMemory, r.Marks[incoming.FieldCategories])
}

func TestApply_NeverOverwritesWhatTheUserChanged(t *testing.T) {
	d := emptyDraft(t, incoming.PurchaseInvoice)
	r := incoming.NewRecognition(*d, day)
	_, err := r.Apply(d, fullProposal(), day)
	require.NoError(t, err)

	before := *d
	require.NoError(t, d.Revise(incoming.Input{SupplierID: d.SupplierID, Reference: "MINE", DocumentDate: d.DocumentDate, DueDate: d.DueDate,
		Currency: d.Currency, PricesIncludeTax: d.PricesIncludeTax, Lines: d.Lines}, day))
	r.NoteEdits(before, *d)

	p := fullProposal()
	p.Reference = incoming.Propose("F-18", incoming.MarkRead)
	p.SupplierID = incoming.Propose("sup-10", incoming.MarkRead)
	filled, err := r.Apply(d, p, day)

	require.NoError(t, err)
	assert.Equal(t, "MINE", d.Reference, "the user's reference stays")
	assert.NotContains(t, filled, incoming.FieldReference)
	assert.NotContains(t, r.Marks, incoming.FieldReference)
	assert.Equal(t, "sup-10", *d.SupplierID, "a value the reader filled may be read again")
}

func TestApply_LeavesFilledInFieldsAlone(t *testing.T) {
	d := draft(t, incoming.PurchaseInvoice, line("Mine", 1000, 500, 2100))
	r := incoming.NewRecognition(*d, day)

	filled, err := r.Apply(d, fullProposal(), day)

	require.NoError(t, err)
	assert.Equal(t, "sup-1", *d.SupplierID)
	assert.Equal(t, "INV-17", d.Reference)
	assert.Equal(t, "Mine", d.Lines[0].Description)
	assert.NotContains(t, filled, incoming.FieldLines)
	assert.NotContains(t, filled, incoming.FieldCategories)
}

func TestApply_GeneralDocumentGetsNoLinesAndKeepsItsKind(t *testing.T) {
	d := emptyDraft(t, incoming.General)
	r := incoming.NewRecognition(*d, day)

	_, err := r.Apply(d, fullProposal(), day)

	require.NoError(t, err)
	assert.Equal(t, incoming.General, d.Kind)
	assert.Empty(t, d.Lines)
}

func TestApply_DropsADueDateBeforeTheDate(t *testing.T) {
	d := emptyDraft(t, incoming.PurchaseInvoice)
	r := incoming.NewRecognition(*d, day)
	p := incoming.Proposal{DocumentDate: incoming.Propose(day, incoming.MarkRead), DueDate: incoming.Propose(day.AddDate(0, 0, -3), incoming.MarkRead)}

	_, err := r.Apply(d, p, day)

	require.NoError(t, err)
	assert.Nil(t, d.DueDate)
	assert.NotContains(t, r.Marks, incoming.FieldDueDate)
}

func TestApply_RefusesABookedDocument(t *testing.T) {
	d := booked(t, line("a", 1000, 100, 2100))
	r := incoming.NewRecognition(*d, day)
	_, err := r.Apply(d, fullProposal(), day)
	assert.ErrorIs(t, err, incoming.ErrNotDraft)
}

func TestNoteEdits_CategoriesAreTheirOwnField(t *testing.T) {
	d := draft(t, incoming.PurchaseInvoice, line("Paper", 1000, 100, 2100))
	before := *d
	after := *d
	after.Lines = []incoming.Line{d.Lines[0]}
	after.Lines[0].LedgerAccountID = str("acc-1")
	r := incoming.NewRecognition(*d, day)

	r.NoteEdits(before, after)

	assert.True(t, r.IsTouched(incoming.FieldCategories))
	assert.False(t, r.IsTouched(incoming.FieldLines))
	assert.False(t, r.IsTouched(incoming.FieldReference))
}

func TestRestart_KeepsTheUsersFields(t *testing.T) {
	r := &incoming.Recognition{Status: incoming.ReadDone, Touched: []incoming.Field{incoming.FieldReference}, ErrorCode: "x"}
	r.Restart(time.Now())
	assert.Equal(t, incoming.ReadPending, r.Status)
	assert.Empty(t, r.ErrorCode)
	assert.True(t, r.IsTouched(incoming.FieldReference))
}

// An empty list is never worth keeping over a reading, whoever emptied it.
func TestApply_FillsLinesTheUserLeftEmpty(t *testing.T) {
	d := emptyDraft(t, incoming.Receipt)
	r := incoming.NewRecognition(*d, day)
	r.Touch(incoming.FieldLines)
	r.Touch(incoming.FieldCategories)
	r.Touch(incoming.FieldReference)

	filled, err := r.Apply(d, fullProposal(), day)

	require.NoError(t, err)
	assert.Len(t, d.Lines, 1)
	assert.Contains(t, filled, incoming.FieldLines)
	assert.Equal(t, []incoming.Field{incoming.FieldReference}, r.Touched, "the lines are the reader's again, the reference is not")
	assert.Equal(t, incoming.MarkMemory, r.Marks[incoming.FieldCategories])
}

// Whether prices include VAT says what the lines' amounts mean.
func TestApply_PricesInclVATGoWithTheLines(t *testing.T) {
	t.Run("the user's lines keep their total", func(t *testing.T) {
		d := draft(t, incoming.PurchaseInvoice, line("Mine", 1000, 500, 2100))
		r := incoming.NewRecognition(*d, day)
		r.Touch(incoming.FieldLines)
		before := d.Totals()

		filled, err := r.Apply(d, fullProposal(), day)

		require.NoError(t, err)
		assert.Equal(t, before, d.Totals())
		assert.NotContains(t, filled, incoming.FieldPrices)
	})
	t.Run("read without lines, the reader's earlier lines keep theirs", func(t *testing.T) {
		d := emptyDraft(t, incoming.PurchaseInvoice)
		r := incoming.NewRecognition(*d, day)
		p := fullProposal()
		_, err := r.Apply(d, p, day)
		require.NoError(t, err)
		p.Lines, p.PricesIncludeTax = incoming.Proposed[[]incoming.Line]{}, incoming.Propose(false, incoming.MarkRead)
		_, err = r.Apply(d, p, day)
		require.NoError(t, err)
		assert.True(t, d.PricesIncludeTax)
	})
	t.Run("lines read the other way than the user set are unsure", func(t *testing.T) {
		d := emptyDraft(t, incoming.PurchaseInvoice)
		r := incoming.NewRecognition(*d, day)
		r.Touch(incoming.FieldPrices)
		_, err := r.Apply(d, fullProposal(), day)
		require.NoError(t, err)
		assert.False(t, d.PricesIncludeTax, "the user's setting stays")
		assert.Equal(t, incoming.MarkUnsure, r.Marks[incoming.FieldLines])
	})
}

func TestApply_KeepsWhereEachValueCameFrom(t *testing.T) {
	d := emptyDraft(t, incoming.PurchaseInvoice)
	r := incoming.NewRecognition(*d, day)
	r.Touch(incoming.FieldReference)
	p := fullProposal()
	p.Lines.V = append(p.Lines.V, line("Ink", 1000, 500, 2100))
	bySupplier := incoming.Origin{Source: "ocr", Reason: incoming.ReasonSupplierMatch, Matched: []string{"vat_number"}}
	p.Origins = map[incoming.Field]incoming.Origin{incoming.FieldSupplier: bySupplier, incoming.FieldReference: {Source: "ocr"}, incoming.FieldLines: {Source: "ai"}}
	p.LineOrigins = []incoming.LineOrigin{{Source: "ai", Category: incoming.FromEarlier, DocumentID: "doc-0"}, {Source: "ai", Category: incoming.FromEarlier, VAT: incoming.FromEarlier}}

	_, err := r.Apply(d, p, day)

	require.NoError(t, err)
	assert.Equal(t, bySupplier, r.Origins[incoming.FieldSupplier])
	assert.NotContains(t, r.Origins, incoming.FieldReference, "the user's field has no remark")
	assert.Equal(t, p.LineOrigins, r.LineOrigins)

	t.Run("a line the user changes loses its own", func(t *testing.T) {
		after := *d
		after.SupplierID = str("sup-mine")
		after.Lines = []incoming.Line{d.Lines[0], d.Lines[1]}
		after.Lines[0].LedgerAccountID = str("acc-1")
		after.Lines[1].VATCodeID = str("vat-1")
		rec := *r
		rec.NoteEdits(*d, after)
		assert.NotContains(t, rec.Origins, incoming.FieldSupplier)
		assert.Equal(t, []incoming.LineOrigin{{Source: "ai"}, {Source: "ai", Category: incoming.FromEarlier}}, rec.LineOrigins)
		assert.Equal(t, incoming.FromEarlier, p.LineOrigins[0].Category, "the reading's own are not changed")

		again := after
		again.Lines = []incoming.Line{after.Lines[0], after.Lines[1]}
		again.Lines[1].Description = "Toner"
		rec.NoteEdits(after, again)
		assert.Equal(t, []incoming.LineOrigin{{Source: "ai"}, {}}, rec.LineOrigins)

		fewer := again
		fewer.Lines = again.Lines[:1]
		rec.NoteEdits(again, fewer)
		assert.Empty(t, rec.LineOrigins, "which line went is not known")
	})
}

// The user gave a line the reader filled in another category: reading again
// must not take it back.
func TestApply_KeepsTheCategoriesTheUserPicked(t *testing.T) {
	setup := func(t *testing.T) (*incoming.Document, *incoming.Recognition, incoming.Proposal) {
		d := emptyDraft(t, incoming.PurchaseInvoice)
		r := incoming.NewRecognition(*d, day)
		p := fullProposal()
		p.Lines.V = []incoming.Line{line("Paper A4", 1000, 1210, 2100), line("Ink", 1000, 500, 2100)}
		p.LineOrigins = []incoming.LineOrigin{{Source: "ocr", Category: incoming.FromEarlier, DocumentID: "doc-0"}, {Source: "ocr", Category: incoming.FromEarlier, DocumentID: "doc-0"}}
		_, err := r.Apply(d, p, day)
		require.NoError(t, err)
		before := *d
		d.Lines = []incoming.Line{d.Lines[0], d.Lines[1]}
		d.Lines[1].LedgerAccountID, d.Lines[1].VATCodeID, d.Lines[1].VATRateBasisPoints = str("mine"), str("vat-9"), 900
		r.NoteEdits(before, *d)
		return d, r, p
	}
	t.Run("they move along to the same line", func(t *testing.T) {
		d, r, p := setup(t)
		p.Lines.V = []incoming.Line{line("Delivery", 1000, 100, 2100), line("Paper A4", 2000, 1210, 2100), line("ink 12", 1000, 600, 2100)}
		fromDefault := incoming.LineOrigin{Source: "ai", Category: incoming.FromSupplier}
		p.LineOrigins = []incoming.LineOrigin{fromDefault, fromDefault, fromDefault}

		filled, err := r.Apply(d, p, day)

		require.NoError(t, err)
		assert.Contains(t, filled, incoming.FieldLines)
		require.Len(t, d.Lines, 3)
		assert.Equal(t, int64(600), d.Lines[2].UnitPriceMinor, "the line itself is read again")
		assert.Equal(t, "mine", *d.Lines[2].LedgerAccountID)
		assert.Equal(t, "vat-9", *d.Lines[2].VATCodeID)
		assert.Equal(t, 900, d.Lines[2].VATRateBasisPoints)
		assert.True(t, r.IsTouched(incoming.FieldCategories))
		assert.Equal(t, []incoming.LineOrigin{
			{Source: "ai", Category: incoming.FromSupplier},
			{Source: "ai", Category: incoming.FromEarlier, DocumentID: "doc-0"},
			{Source: "ai"},
		}, r.LineOrigins, "a category that is kept keeps its remark, the user's has none")
	})
	t.Run("the lines stay when one is not there anymore", func(t *testing.T) {
		d, r, p := setup(t)
		p.Lines.V = []incoming.Line{line("Paper A4", 9000, 1210, 2100), line("lnk", 1000, 500, 2100)}

		filled, err := r.Apply(d, p, day)

		require.NoError(t, err)
		assert.NotContains(t, filled, incoming.FieldLines)
		assert.Equal(t, int64(1000), d.Lines[0].QuantityMilli)
		assert.Equal(t, "mine", *d.Lines[1].LedgerAccountID)
	})
}

// QA3 (#210): a read takes one of the document's AI reads before the AI
// is asked, so two readers at once cannot both take the last one.
func TestRecognition_ReserveAIRead(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	r := &incoming.Recognition{AIReads: incoming.MaxAIReads - 1}
	assert.True(t, r.ReserveAIRead("a", now))
	assert.Equal(t, incoming.MaxAIReads, r.AIReads)
	assert.False(t, r.ReserveAIRead("b", now), "none left")
	assert.Equal(t, incoming.MaxAIReads, r.AIReads)
	assert.False(t, r.MayAskAI())

	r.ReleaseAIRead("a")
	assert.Equal(t, incoming.MaxAIReads-1, r.AIReads, "given back when the AI was not asked")
	r.ReleaseAIRead("a")
	assert.Equal(t, incoming.MaxAIReads-1, r.AIReads, "only a reserved read is given back")
	r.ReleaseAIRead("b")
	assert.Equal(t, incoming.MaxAIReads-1, r.AIReads, "b never reserved one")
}

// QA4 (#224): a reservation is kept with the time it was taken until its
// read finishes; asked or not, the reservation then goes.
func TestRecognition_AIReadReservationEndsWithItsRead(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	r := &incoming.Recognition{}
	require.True(t, r.ReserveAIRead("a", now))
	assert.Equal(t, []incoming.AIReadReservation{{ID: "a", At: now}}, r.AIReadReservations)

	r.KeepAIRead("a")
	assert.Equal(t, 1, r.AIReads, "the AI was asked: the read counts")
	assert.Empty(t, r.AIReadReservations)

	// Two readers at once: each ends its own reservation.
	require.True(t, r.ReserveAIRead("b", now))
	later := now.Add(time.Minute)
	require.True(t, r.ReserveAIRead("c", later))
	assert.Equal(t, 3, r.AIReads)
	r.KeepAIRead("c")
	assert.Equal(t, []incoming.AIReadReservation{{ID: "b", At: now}}, r.AIReadReservations, "the other reader's reservation stands")
	r.ReleaseAIRead("b")
	assert.Equal(t, 2, r.AIReads)
	assert.Empty(t, r.AIReadReservations)
}

// QA4 (#224): a reader that crashed between reserving and recording its
// read never ends its reservation. Older than
// incoming.AIReadReservationTimeout, the next reservation gives it back
// first, so the document is not left at the cap with fewer real asks.
// QA5 (#232): only that one is given back, and should its reader end
// after all, it touches no other reader's reservation.
func TestRecognition_ReserveAIReadGivesBackAStaleReservation(t *testing.T) {
	then := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	r := &incoming.Recognition{AIReads: incoming.MaxAIReads - 1}
	require.True(t, r.ReserveAIRead("crashed", then))
	// The reader crashed: nothing ends the reservation.

	soon := then.Add(incoming.AIReadReservationTimeout - time.Second)
	assert.False(t, r.ReserveAIRead("early", soon), "a reader may still be at work")
	assert.Equal(t, incoming.MaxAIReads, r.AIReads)

	late := then.Add(incoming.AIReadReservationTimeout)
	assert.True(t, r.ReserveAIRead("next", late), "the stale one is given back, then taken again")
	assert.Equal(t, incoming.MaxAIReads, r.AIReads)
	assert.Equal(t, []incoming.AIReadReservation{{ID: "next", At: late}}, r.AIReadReservations, "only the new reservation")

	// The crashed reader came back after all: its reservation is gone,
	// so it gives nothing back and leaves the new one alone.
	r.ReleaseAIRead("crashed")
	assert.Equal(t, incoming.MaxAIReads, r.AIReads)
	assert.Equal(t, []incoming.AIReadReservation{{ID: "next", At: late}}, r.AIReadReservations)
}

// QA5 (#232): only the reservations past the timeout are given back; a
// younger one of a reader still at work stands.
func TestRecognition_ReserveAIReadGivesBackOnlyTheStaleOnes(t *testing.T) {
	then := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	r := &incoming.Recognition{AIReads: incoming.MaxAIReads - 2}
	require.True(t, r.ReserveAIRead("old", then))
	young := then.Add(10 * time.Minute)
	require.True(t, r.ReserveAIRead("young", young))

	late := then.Add(incoming.AIReadReservationTimeout)
	require.True(t, r.ReserveAIRead("next", late))
	assert.Equal(t, incoming.MaxAIReads, r.AIReads)
	assert.Equal(t, []incoming.AIReadReservation{{ID: "young", At: young}, {ID: "next", At: late}}, r.AIReadReservations)
}

// QA5 (#232): reader A takes the last AI read and is slow; reader B gives
// A's back as stale and takes it. When A ends, B's reservation stands,
// so a third reader C cannot ask the AI while B is still asking.
func TestRecognition_ASlowReaderLeavesTheNextReadersReservationAlone(t *testing.T) {
	for _, tc := range []struct {
		name string
		// asked is whether A asked the AI after all.
		asked bool
		reads int
	}{
		// A's ask happened: it counts, the reads tell how often it was
		// asked.
		{"A asked the AI", true, incoming.MaxAIReads + 1},
		{"A did not ask", false, incoming.MaxAIReads},
	} {
		t.Run(tc.name, func(t *testing.T) {
			then := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
			r := &incoming.Recognition{AIReads: incoming.MaxAIReads - 1}
			require.True(t, r.ReserveAIRead("A", then))

			late := then.Add(incoming.AIReadReservationTimeout + time.Minute)
			require.True(t, r.ReserveAIRead("B", late), "A's is stale")
			assert.Equal(t, incoming.MaxAIReads, r.AIReads)

			if tc.asked {
				r.KeepAIRead("A")
			} else {
				r.ReleaseAIRead("A")
			}
			assert.Equal(t, []incoming.AIReadReservation{{ID: "B", At: late}}, r.AIReadReservations, "B's reservation is intact")
			assert.Equal(t, tc.reads, r.AIReads)
			assert.False(t, r.ReserveAIRead("C", late), "never a 4th ask while B asks")

			r.KeepAIRead("B")
			assert.Equal(t, tc.reads, r.AIReads, "B's ask counts")
			assert.Empty(t, r.AIReadReservations)
		})
	}
}

// QA5 (#232): the AI is given less time than a reservation may stand, so
// a slow reader is cut off before its reservation can be taken as stale.
func TestAIReadTimeoutIsShorterThanTheReservationTimeout(t *testing.T) {
	assert.Less(t, incoming.AIReadTimeout, incoming.AIReadReservationTimeout)
}
