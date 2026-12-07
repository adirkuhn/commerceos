package journal_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/journal"
)

var (
	day = time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	now = time.Date(2026, 4, 2, 10, 0, 0, 0, time.UTC)
)

func lines(amounts ...int64) []journal.Line {
	out := make([]journal.Line, len(amounts))
	for i, a := range amounts {
		out[i] = journal.Line{AccountID: "acc-" + string(rune('a'+i)), AmountMinor: a}
	}
	return out
}

func TestNewEntry_balancedManualEntry(t *testing.T) {
	e, err := journal.NewEntry("t1", journal.Draft{
		Kind: journal.KindManual, Date: time.Date(2026, 3, 31, 15, 4, 0, 0, time.FixedZone("x", 3600)),
		Description: "  Year-end accrual  ", Lines: lines(12100, -10000, -2100),
	}, now)
	require.NoError(t, err)
	assert.Equal(t, "t1", e.TenantID)
	assert.Equal(t, journal.KindManual, e.Kind)
	assert.Equal(t, day, e.Date, "kept as a calendar day")
	assert.Equal(t, "Year-end accrual", e.Description)
	assert.Equal(t, now, e.CreatedAt)
	require.Len(t, e.Lines, 3)
	for i, l := range e.Lines {
		assert.Equal(t, i, l.Position)
	}
	assert.Equal(t, int64(12100), e.Total())
	assert.Equal(t, int64(12100), e.Lines[0].Debit())
	assert.Equal(t, int64(0), e.Lines[0].Credit())
	assert.Equal(t, int64(10000), e.Lines[1].Credit())
}

func TestNewEntry_rejects(t *testing.T) {
	src := &journal.Source{Type: "sales_invoice", ID: "inv-1", Version: 1}
	cases := map[string]struct {
		draft journal.Draft
		want  error
	}{
		"unbalanced":        {journal.Draft{Kind: journal.KindManual, Date: day, Lines: lines(100, -99)}, journal.ErrUnbalanced},
		"one line":          {journal.Draft{Kind: journal.KindManual, Date: day, Lines: lines(100)}, journal.ErrTooFewLines},
		"zero line":         {journal.Draft{Kind: journal.KindManual, Date: day, Lines: lines(100, -100, 0)}, journal.ErrZeroLine},
		"no date":           {journal.Draft{Kind: journal.KindManual, Lines: lines(100, -100)}, journal.ErrDateRequired},
		"no account":        {journal.Draft{Kind: journal.KindManual, Date: day, Lines: []journal.Line{{AmountMinor: 1}, {AccountID: "b", AmountMinor: -1}}}, journal.ErrAccountRequired},
		"reversal by hand":  {journal.Draft{Kind: journal.KindReversal, Date: day, Lines: lines(100, -100)}, journal.ErrInvalidKind},
		"unknown kind":      {journal.Draft{Kind: "other", Date: day, Lines: lines(100, -100)}, journal.ErrInvalidKind},
		"auto, no source":   {journal.Draft{Kind: journal.KindAuto, Date: day, Lines: lines(100, -100)}, journal.ErrInvalidSource},
		"manual, a source":  {journal.Draft{Kind: journal.KindManual, Date: day, Source: src, Lines: lines(100, -100)}, journal.ErrInvalidSource},
		"bad source type":   {journal.Draft{Kind: journal.KindAuto, Date: day, Source: &journal.Source{Type: "Sales Invoice", ID: "x", Version: 1}, Lines: lines(100, -100)}, journal.ErrInvalidSource},
		"source version 0":  {journal.Draft{Kind: journal.KindAuto, Date: day, Source: &journal.Source{Type: "sales_invoice", ID: "x"}, Lines: lines(100, -100)}, journal.ErrInvalidSource},
		"source without id": {journal.Draft{Kind: journal.KindAuto, Date: day, Source: &journal.Source{Type: "sales_invoice", Version: 1}, Lines: lines(100, -100)}, journal.ErrInvalidSource},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := journal.NewEntry("t1", c.draft, now)
			assert.True(t, errors.Is(err, c.want), "got %v", err)
		})
	}
}

func TestNewEntry_autoEntryKeepsItsSource(t *testing.T) {
	src := journal.Source{Type: "sales_invoice", ID: "inv-1", Version: 2}
	e, err := journal.NewEntry("t1", journal.Draft{Kind: journal.KindAuto, Date: day, Source: &src, Lines: lines(500, -500)}, now)
	require.NoError(t, err)
	require.NotNil(t, e.Source)
	assert.Equal(t, src, *e.Source)
}

func TestReverse_negatesEveryLine(t *testing.T) {
	e, err := journal.NewEntry("t1", journal.Draft{Kind: journal.KindManual, Date: day, Lines: []journal.Line{
		{AccountID: "a", AmountMinor: 700, Description: "rent"}, {AccountID: "b", AmountMinor: -700},
	}}, now)
	require.NoError(t, err)
	e.ID = "e1"

	r, err := e.Reverse(day.AddDate(0, 0, 1), now)
	require.NoError(t, err)
	assert.Equal(t, journal.KindReversal, r.Kind)
	assert.Equal(t, "e1", r.ReversesID)
	assert.Equal(t, "t1", r.TenantID)
	assert.Equal(t, day.AddDate(0, 0, 1), r.Date)
	assert.Nil(t, r.Source)
	require.Len(t, r.Lines, 2)
	assert.Equal(t, journal.Line{Position: 0, AccountID: "a", AmountMinor: -700, Description: "rent"}, r.Lines[0])
	assert.Equal(t, journal.Line{Position: 1, AccountID: "b", AmountMinor: 700}, r.Lines[1])
}

func TestReverse_rejects(t *testing.T) {
	base := func() *journal.Entry {
		e, err := journal.NewEntry("t1", journal.Draft{Kind: journal.KindManual, Date: day, Lines: lines(1, -1)}, now)
		require.NoError(t, err)
		e.ID = "e1"
		return e
	}
	t.Run("already reversed", func(t *testing.T) {
		e := base()
		e.ReversedByID = "e2"
		_, err := e.Reverse(day, now)
		assert.ErrorIs(t, err, journal.ErrAlreadyReversed)
	})
	t.Run("a reversal", func(t *testing.T) {
		e := base()
		r, err := e.Reverse(day, now)
		require.NoError(t, err)
		r.ID = "e2"
		_, err = r.Reverse(day, now)
		assert.ErrorIs(t, err, journal.ErrReverseReversal)
	})
	t.Run("dated before the entry", func(t *testing.T) {
		_, err := base().Reverse(day.AddDate(0, 0, -1), now)
		assert.ErrorIs(t, err, journal.ErrReversalBeforeEntry)
	})
	t.Run("no date", func(t *testing.T) {
		_, err := base().Reverse(time.Time{}, now)
		assert.ErrorIs(t, err, journal.ErrDateRequired)
	})
}

func TestBalance_closing(t *testing.T) {
	b := journal.Balance{OpeningMinor: 1000, DebitMinor: 500, CreditMinor: 200}
	assert.Equal(t, int64(1300), b.ClosingMinor())
}

func TestLineFromSides(t *testing.T) {
	l, err := journal.LineFromSides("a", 500, 0, "x")
	require.NoError(t, err)
	assert.Equal(t, journal.Line{AccountID: "a", AmountMinor: 500, Description: "x"}, l)
	l, err = journal.LineFromSides("a", 0, 500, "")
	require.NoError(t, err)
	assert.Equal(t, int64(-500), l.AmountMinor)
	_, err = journal.LineFromSides("a", 1, 1, "")
	assert.ErrorIs(t, err, journal.ErrBothSides)
	_, err = journal.LineFromSides("a", -1, 0, "")
	assert.ErrorIs(t, err, journal.ErrZeroLine)
}

func TestNewEntry_keepsLineVATCodeAndParty(t *testing.T) {
	vat, cust, sup := "vat-21", "cust-1", "sup-1"
	e, err := journal.NewEntry("t1", journal.Draft{
		Kind: journal.KindAuto, Date: day, Source: &journal.Source{Type: "sales_invoice", ID: "inv-1", Version: 1},
		Lines: []journal.Line{
			{AccountID: "debtors", AmountMinor: 12100, CustomerID: &cust},
			{AccountID: "sales", AmountMinor: -10000, VATCodeID: &vat},
			{AccountID: "vat", AmountMinor: -2100, VATCodeID: &vat},
		},
	}, now)
	require.NoError(t, err)
	assert.Equal(t, &cust, e.Lines[0].CustomerID)
	assert.Equal(t, &vat, e.Lines[1].VATCodeID)

	r, err := e.Reverse(day, now)
	require.NoError(t, err)
	assert.Equal(t, &cust, r.Lines[0].CustomerID, "a reversal keeps the party")
	assert.Equal(t, &vat, r.Lines[2].VATCodeID, "and the VAT code")

	_, err = journal.NewEntry("t1", journal.Draft{Kind: journal.KindManual, Date: day, Lines: []journal.Line{
		{AccountID: "a", AmountMinor: 1, CustomerID: &cust, SupplierID: &sup}, {AccountID: "b", AmountMinor: -1},
	}}, now)
	assert.ErrorIs(t, err, journal.ErrTwoParties)
}

func TestSameLines(t *testing.T) {
	vat := "vat-21"
	a := []journal.Line{{AccountID: "x", AmountMinor: 5, VATCodeID: &vat}, {AccountID: "y", AmountMinor: -5, Description: "d"}}
	b := []journal.Line{{AccountID: "x", AmountMinor: 5, VATCodeID: &vat}, {AccountID: "y", AmountMinor: -5, Description: "d"}}
	assert.True(t, journal.SameLines(a, b))
	b[1].Description = "other"
	assert.False(t, journal.SameLines(a, b))
	assert.False(t, journal.SameLines(a, a[:1]))
}

func TestReverse_turnsTheForeignAmountToo(t *testing.T) {
	on := time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
	e := &journal.Entry{ID: "e1", Date: on, Lines: []journal.Line{
		{AccountID: "deb", AmountMinor: 909, ForeignCurrency: "USD", ForeignAmountMinor: 1000},
		{AccountID: "sales", AmountMinor: -909, ForeignCurrency: "USD", ForeignAmountMinor: -1000},
	}}
	r, err := e.Reverse(on, on)
	if err != nil {
		t.Fatal(err)
	}
	if r.Lines[0].AmountMinor != -909 || r.Lines[0].ForeignCurrency != "USD" || r.Lines[0].ForeignAmountMinor != -1000 {
		t.Fatalf("reversal line %+v", r.Lines[0])
	}
}

// An automatic entry booked on the first open day because its document's
// date is locked keeps the document's date: the period it belongs to.
func TestNewEntry_keepsTheDocumentDateOfAnEntryMovedPastTheLock(t *testing.T) {
	src := journal.Source{Type: "sales_invoice", ID: "inv-1", Version: 1}
	doc := time.Date(2026, 2, 14, 9, 0, 0, 0, time.UTC)
	e, err := journal.NewEntry("t1", journal.Draft{Kind: journal.KindAuto, Date: day, DocumentDate: doc, Source: &src, Lines: lines(500, -500)}, now)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 2, 14, 0, 0, 0, 0, time.UTC), e.DocumentDate)

	same, err := journal.NewEntry("t1", journal.Draft{Kind: journal.KindAuto, Date: day, DocumentDate: day, Source: &src, Lines: lines(500, -500)}, now)
	require.NoError(t, err)
	assert.True(t, same.DocumentDate.IsZero(), "kept only when it differs from the entry's date")

	_, err = journal.NewEntry("t1", journal.Draft{Kind: journal.KindAuto, Date: day, DocumentDate: day.AddDate(0, 0, 1), Source: &src, Lines: lines(500, -500)}, now)
	assert.ErrorIs(t, err, journal.ErrDocumentDateAfterEntry)
	_, err = journal.NewEntry("t1", journal.Draft{Kind: journal.KindManual, Date: day, DocumentDate: doc, Lines: lines(500, -500)}, now)
	assert.ErrorIs(t, err, journal.ErrDocumentDateAfterEntry, "only an entry posted from a document has one")
}
