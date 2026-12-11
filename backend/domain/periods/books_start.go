package periods

import (
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// The books can start on a day the shop picks: documents dated before it
// stay as records but are not posted, and the years and VAT periods are
// laid out from it.
var (
	ErrBeforeBooks      = errs.New("BEFORE_BOOKS_START", "this date is before the day the books start")
	ErrBooksStartDay    = errs.New("BOOKS_START_DAY", "the books start on the first day of a month")
	ErrBooksStartFuture = errs.New("BOOKS_START_FUTURE", "the books cannot start in the future")
	// ErrBooksStartBlocked: the detail lists the reasons
	// (BooksStartBlocker values).
	ErrBooksStartBlocked = errs.NewWithCause("BOOKS_START_BLOCKED", "the day the books start cannot be changed to this date")
)

// CheckBooksStart says whether the books can start on from: the first of
// a month, so no VAT period is cut in two, and not after today.
func CheckBooksStart(from, today time.Time) error {
	if from.Day() != 1 {
		return ErrBooksStartDay
	}
	if from.After(today) {
		return ErrBooksStartFuture
	}
	return nil
}

// BooksStartMovesEarlier: documents between to and from post again. No
// date (nil) is the earliest start there is.
func BooksStartMovesEarlier(from, to *time.Time) bool {
	return from != nil && (to == nil || to.Before(*from))
}

// BooksStartBlocker is one reason the books cannot start on a day.
type BooksStartBlocker string

const (
	// BooksOwnEntries: entries made by hand, or opening balances, before
	// the day.
	BooksOwnEntries BooksStartBlocker = "own_entries"
	// BooksYearClosed: a year starting before the day is closed.
	BooksYearClosed BooksStartBlocker = "year_closed"
	// BooksVATFiled: a VAT, OSS or correction return filed here counts
	// entries that would go.
	BooksVATFiled BooksStartBlocker = "vat_filed"
	// BooksVATSplit: the day falls inside a filed VAT period.
	BooksVATSplit BooksStartBlocker = "vat_split"
	// BooksLaterLocked: moving the day back posts older documents, but a
	// closed year or filed VAT period already builds on the current start.
	BooksLaterLocked BooksStartBlocker = "later_locked"
	// BooksOpening: moving the day back with an opening balance standing
	// would count those documents twice.
	BooksOpening BooksStartBlocker = "opening_balance"
)

// BooksStartState is what starting the books on a day would do.
type BooksStartState struct {
	// Entries posted from documents, and their reversals, that would go.
	Entries int
	// VATElsewhere are the VAT periods filed elsewhere that would go.
	VATElsewhere int
	// OwnEntries are the shop's own entries before the day.
	OwnEntries  int
	YearClosed  bool
	VATFiled    bool
	VATSplit    bool
	LaterLocked bool
	Opening     bool
}

// Blockers lists why the books cannot start on the day; none means they
// can.
func (s BooksStartState) Blockers() []BooksStartBlocker {
	var out []BooksStartBlocker
	for _, b := range []struct {
		on bool
		b  BooksStartBlocker
	}{
		{s.OwnEntries > 0, BooksOwnEntries},
		{s.YearClosed, BooksYearClosed},
		{s.VATFiled, BooksVATFiled},
		{s.VATSplit, BooksVATSplit},
		{s.LaterLocked, BooksLaterLocked},
		{s.Opening, BooksOpening},
	} {
		if b.on {
			out = append(out, b.b)
		}
	}
	return out
}

// Check is ErrBooksStartBlocked, with the reasons, unless the books can
// start on the day.
func (s BooksStartState) Check() error {
	bs := s.Blockers()
	if len(bs) == 0 {
		return nil
	}
	names := make([]string, len(bs))
	for i, b := range bs {
		names[i] = string(b)
	}
	return fmt.Errorf("%w: %s", ErrBooksStartBlocked, strings.Join(names, ", "))
}
