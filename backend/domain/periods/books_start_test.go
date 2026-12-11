package periods_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/periods"
)

func bday(y int, m time.Month, d int) *time.Time {
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &t
}

func TestCheckBooksStart(t *testing.T) {
	today := *bday(2026, 12, 11)
	assert.NoError(t, periods.CheckBooksStart(*bday(2026, 1, 1), today))
	assert.NoError(t, periods.CheckBooksStart(*bday(2026, 12, 1), today))
	assert.ErrorIs(t, periods.CheckBooksStart(*bday(2026, 1, 2), today), periods.ErrBooksStartDay)
	assert.ErrorIs(t, periods.CheckBooksStart(*bday(2027, 1, 1), today), periods.ErrBooksStartFuture)
}

func TestBooksStartMovesEarlier(t *testing.T) {
	a, b := bday(2025, 1, 1), bday(2026, 1, 1)
	assert.False(t, periods.BooksStartMovesEarlier(nil, b), "a first date only removes")
	assert.False(t, periods.BooksStartMovesEarlier(a, b))
	assert.False(t, periods.BooksStartMovesEarlier(a, a))
	assert.True(t, periods.BooksStartMovesEarlier(b, a))
	assert.True(t, periods.BooksStartMovesEarlier(b, nil), "no date: everything posts again")
}

func TestBooksStartState_Check(t *testing.T) {
	assert.NoError(t, periods.BooksStartState{Entries: 10, VATElsewhere: 3}.Check())
	s := periods.BooksStartState{OwnEntries: 2, YearClosed: true, VATFiled: true, VATSplit: true, LaterLocked: true, Opening: true}
	assert.Equal(t, []periods.BooksStartBlocker{periods.BooksOwnEntries, periods.BooksYearClosed, periods.BooksVATFiled,
		periods.BooksVATSplit, periods.BooksLaterLocked, periods.BooksOpening}, s.Blockers())
	err := periods.BooksStartState{OwnEntries: 1, YearClosed: true}.Check()
	assert.ErrorIs(t, err, periods.ErrBooksStartBlocked)
	assert.ErrorContains(t, err, "own_entries, year_closed")
}

func TestLock_beforeTheBooksStart(t *testing.T) {
	l := periods.Lock{BooksFrom: bday(2026, 1, 1)}
	assert.Equal(t, bday(2025, 12, 31), l.Date())
	assert.Equal(t, bday(2026, 1, 1), l.FirstOpen())
	assert.ErrorIs(t, l.Check(*bday(2025, 12, 31), false), periods.ErrBeforeBooks)
	assert.ErrorIs(t, l.Check(*bday(2025, 12, 31), true), periods.ErrBeforeBooks, "a closing entry neither")
	assert.NoError(t, l.Check(*bday(2026, 1, 1), false))
	l.VATTo = bday(2026, 3, 31)
	assert.Equal(t, bday(2026, 3, 31), l.Date(), "the later of the two")
	assert.ErrorIs(t, l.Check(*bday(2026, 2, 1), false), periods.ErrLocked)
}
