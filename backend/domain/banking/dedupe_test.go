package banking_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/dedupe"
)

func oct(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }

func drow(id string, src banking.Source, d int, amount int64, name, desc string) banking.Transaction {
	return banking.Transaction{ID: id, AccountID: "acc", Source: src, BookingDate: oct(d), AmountMinor: amount,
		CounterpartyName: name, Description: desc, CreatedAt: oct(d)}
}

func TestSimilarity(t *testing.T) {
	assert.Equal(t, 1.0, banking.Similarity("Payment from Acme Payments Ltd", "ACME Payment from Acme Pay"))
	assert.Equal(t, 0.0, banking.Similarity("Rent October", "Coffee shop"))
	assert.Equal(t, 0.0, banking.Similarity("", "anything"))
	assert.InDelta(t, 0.5, banking.Similarity("Insurance premium", "Premium Garden"), 0.001)
}

func TestMatchExisting_adoptsAcrossSources(t *testing.T) {
	existing := []banking.Transaction{
		drow("old-1", banking.SourceManual, 10, 12500, "", "Payment from Acme Payments"),
		drow("old-2", banking.SourceManual, 11, -4000, "Hosting Co", "invoice 77"),
	}
	incoming := []banking.Transaction{
		drow("", banking.SourceAPI, 11, -4000, "HOSTING CO BV", "inv 77"),
		drow("", banking.SourceAPI, 12, 12500, "", "ACME Payment from Acme Pay"),
		drow("", banking.SourceAPI, 12, 999, "", "new one"),
	}
	got := banking.MatchExisting(incoming, existing)
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "old-2"}, {Index: 1, ID: "old-1"}}, got)
}

func TestMatchExisting_oneToOne(t *testing.T) {
	existing := []banking.Transaction{drow("old", banking.SourceManual, 10, 500, "Bakery", "")}
	incoming := []banking.Transaction{
		drow("", banking.SourceAPI, 10, 500, "Bakery", ""),
		drow("", banking.SourceAPI, 10, 500, "Bakery", ""),
	}
	got := banking.MatchExisting(incoming, existing)
	assert.Len(t, got, 1, "the second identical bank row is added, not folded onto the same stored row")
}

func TestMatchExisting_refuses(t *testing.T) {
	base := drow("old", banking.SourceManual, 10, 500, "Bakery", "bread")
	cases := map[string]banking.Transaction{
		"too far apart":   drow("", banking.SourceAPI, 13, 500, "Bakery", "bread"),
		"other amount":    drow("", banking.SourceAPI, 10, 501, "Bakery", "bread"),
		"same source":     drow("", banking.SourceManual, 10, 500, "Bakery", "bread"),
		"texts unrelated": drow("", banking.SourceAPI, 10, 500, "Garage", "tyres"),
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Empty(t, banking.MatchExisting([]banking.Transaction{in}, []banking.Transaction{base}))
		})
	}
	t.Run("different IBANs", func(t *testing.T) {
		a, b := base, drow("", banking.SourceAPI, 10, 500, "Bakery", "bread")
		a.CounterpartyIBAN, b.CounterpartyIBAN = "NL91ABNA0417164300", "NL20INGB0001234567"
		assert.Empty(t, banking.MatchExisting([]banking.Transaction{b}, []banking.Transaction{a}))
	})
	t.Run("same IBAN, other text", func(t *testing.T) {
		a, b := base, drow("", banking.SourceAPI, 11, 500, "X", "y")
		a.CounterpartyIBAN, b.CounterpartyIBAN = "NL91ABNA0417164300", "NL91ABNA0417164300"
		assert.Len(t, banking.MatchExisting([]banking.Transaction{b}, []banking.Transaction{a}), 1)
	})
	t.Run("provider fee row", func(t *testing.T) {
		fee := base
		p := "payout"
		fee.PayoutOf = &p
		assert.Empty(t, banking.MatchExisting([]banking.Transaction{drow("", banking.SourceAPI, 10, 500, "Bakery", "bread")}, []banking.Transaction{fee}))
	})
}

func TestMatchExisting_closestDayWins(t *testing.T) {
	existing := []banking.Transaction{
		drow("far", banking.SourceManual, 8, 500, "Bakery", ""),
		drow("near", banking.SourceManual, 10, 500, "Bakery", ""),
	}
	got := banking.MatchExisting([]banking.Transaction{drow("", banking.SourceAPI, 10, 500, "Bakery", "")}, existing)
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "near"}}, got)
}

func TestSuspectedDuplicates(t *testing.T) {
	matched := drow("manual-1", banking.SourceManual, 10, 700, "Shop", "order 5")
	matched.LinkedMinor = 700
	apiRow := drow("api-1", banking.SourceAPI, 10, 700, "SHOP", "order 5")
	apiRow.CreatedAt = oct(1) // stored first, but the matched row is kept
	rows := []banking.Transaction{
		matched, apiRow,
		// two equal rows of one source are not suspects
		drow("manual-2", banking.SourceManual, 12, 300, "Cafe", ""),
		drow("manual-3", banking.SourceManual, 12, 300, "Cafe", ""),
		// neither matched: the one stored first is kept
		drow("file-1", banking.SourceFile, 14, -50, "Bank", "fee"),
		drow("manual-4", banking.SourceManual, 13, -50, "Bank", "fee"),
	}
	got := banking.SuspectedDuplicates(rows)
	if assert.Len(t, got, 2) {
		assert.Equal(t, "manual-4", got[0].Keep.ID)
		assert.Equal(t, "file-1", got[0].Drop.ID)
		assert.Equal(t, "manual-1", got[1].Keep.ID)
		assert.Equal(t, "api-1", got[1].Drop.ID)
	}
}

func TestCheckMerge(t *testing.T) {
	a := drow("a", banking.SourceManual, 10, 700, "", "")
	b := drow("b", banking.SourceAPI, 11, 700, "", "")
	assert.NoError(t, banking.CheckMerge(a, b))
	assert.ErrorIs(t, banking.CheckMerge(a, a), banking.ErrMergeSame)
	far := b
	far.BookingDate = oct(13)
	assert.ErrorIs(t, banking.CheckMerge(a, far), banking.ErrMergeMismatch)
	other := b
	other.AmountMinor = 701
	assert.ErrorIs(t, banking.CheckMerge(a, other), banking.ErrMergeMismatch)
	a.LinkedMinor, b.LinkedMinor = 700, 100
	assert.ErrorIs(t, banking.CheckMerge(a, b), banking.ErrMergeBothMatched)
}

// A super admin's merge runs past row-level security: two rows of
// different shops are refused as not found, whatever else they share.
func TestCheckMerge_otherShop(t *testing.T) {
	a := drow("a", banking.SourceManual, 10, 700, "", "")
	b := drow("b", banking.SourceAPI, 11, 700, "", "")
	a.TenantID, b.TenantID = "shop-1", "shop-2"
	assert.ErrorIs(t, banking.CheckMerge(a, b), banking.ErrTransactionNotFound)
}

func TestSpanOverlap(t *testing.T) {
	first, last := oct(5), oct(20)
	s := banking.Span{First: &first, Last: &last, Count: 9}
	assert.Equal(t, &banking.Period{From: oct(15), To: oct(20)}, s.Overlap(oct(15), oct(30)))
	assert.Equal(t, &banking.Period{From: oct(5), To: oct(10)}, s.Overlap(oct(1), oct(10)))
	assert.Nil(t, s.Overlap(oct(21), oct(30)))
	assert.Nil(t, banking.Span{}.Overlap(oct(1), oct(30)))
}

// Statement files of two formats are two feeds: a CAMT statement adopts
// the rows a CSV export of the same days brought; a second file of the
// same format does not (its keys tell its own repeats apart).
func TestMatchExisting_fileFormatsAreFeeds(t *testing.T) {
	csv := drow("csv-1", banking.SourceFile, 10, 450, "Bakery", "")
	csv.Format = "csv"
	camt := drow("", banking.SourceFile, 10, 450, "BAKERY", "")
	camt.Format = "camt"
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "csv-1"}}, banking.MatchExisting([]banking.Transaction{camt}, []banking.Transaction{csv}))

	again := camt
	again.Format = "csv"
	assert.Empty(t, banking.MatchExisting([]banking.Transaction{again}, []banking.Transaction{csv}))

	assert.True(t, banking.SameFeed(drow("", banking.SourceAPI, 1, 1, "", ""), drow("", banking.SourceAPI, 2, 1, "", "")))
	assert.False(t, banking.SameFeed(csv, camt))
}

// Two live connections of different providers on one account are two
// feeds (#119): after a switch from one API provider to another, the new
// provider's rows adopt the old one's. Rows of one provider stay one feed,
// whichever connection of it brought them.
func TestMatchExisting_apiProvidersAreFeeds(t *testing.T) {
	revolut := drow("rev-1", banking.SourceAPI, 10, -450, "Bakery", "card payment")
	revolut.Provider = banking.FeedRevolut
	eb := drow("", banking.SourceAPI, 10, -450, "BAKERY", "")
	eb.Provider = banking.FeedEnableBanking
	assert.False(t, banking.SameFeed(revolut, eb))
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "rev-1"}}, banking.MatchExisting([]banking.Transaction{eb}, []banking.Transaction{revolut}))

	again := eb
	again.Provider = banking.FeedRevolut
	assert.True(t, banking.SameFeed(revolut, again))
	assert.Empty(t, banking.MatchExisting([]banking.Transaction{again}, []banking.Transaction{revolut}))

	// A row read before providers were recorded is from an unknown
	// connection: another feed than any provider's.
	legacy := revolut
	legacy.Provider = ""
	assert.False(t, banking.SameFeed(legacy, eb))

	// The provider says nothing about a file's or a typed row's feed.
	csv := drow("", banking.SourceFile, 10, -450, "Bakery", "")
	csv.Format = "csv"
	assert.False(t, banking.SameFeed(csv, eb))
	assert.True(t, banking.SameFeed(drow("", banking.SourceManual, 1, 1, "", ""), drow("", banking.SourceManual, 2, 1, "", "")))
}

// A row typed in by hand and the same transaction a bookkeeping import
// brought later are two feeds (#73, #127): both are "manual", but only
// the import's row carries its link.
func TestSuspectedDuplicates_typedAndImportedRows(t *testing.T) {
	typed := drow("typed", banking.SourceManual, 10, 2500, "Print shop", "flyers")
	imported := drow("imported", banking.SourceManual, 11, 2500, "PRINT SHOP", "flyers october")
	imported.BookkeepingImport = true
	typedTwin := drow("typed-2", banking.SourceManual, 10, 2500, "Print shop", "flyers")

	got := banking.SuspectedDuplicates([]banking.Transaction{typed, imported})
	if assert.Len(t, got, 1) {
		assert.Equal(t, banking.DuplicateAlikeText, got[0].Reason)
	}
	assert.Empty(t, banking.SuspectedDuplicates([]banking.Transaction{typed, typedTwin}), "two typed rows can be genuine repeats")
	assert.False(t, banking.SameFeed(typed, imported))
	assert.True(t, banking.SameFeed(typed, typedTwin))
}

// Rows with nothing to compare -- no IBAN on either side and a text too
// short to tell -- are offered on amount and date alone, as a weak pair,
// only where nothing else on the account could be the other half
// (#73, #127). They are never adopted on that alone.
func TestSuspectedDuplicates_amountAndDateOnly(t *testing.T) {
	bare := drow("api", banking.SourceAPI, 10, 1999, "", "")
	short := drow("typed", banking.SourceManual, 11, 1999, "", "ok")

	got := banking.SuspectedDuplicates([]banking.Transaction{bare, short})
	if assert.Len(t, got, 1) {
		assert.Equal(t, banking.DuplicateAmountDate, got[0].Reason)
		assert.True(t, got[0].Weak())
	}
	assert.Empty(t, banking.MatchExisting([]banking.Transaction{bare}, []banking.Transaction{short}), "an import never adopts on amount and date alone")

	t.Run("ambiguous: another row could be the other half", func(t *testing.T) {
		other := drow("api-2", banking.SourceAPI, 12, 1999, "", "")
		assert.Empty(t, banking.SuspectedDuplicates([]banking.Transaction{bare, short, other}))
	})
	t.Run("texts that tell them apart", func(t *testing.T) {
		a := drow("api", banking.SourceAPI, 10, 1999, "Garage", "winter tyres")
		b := drow("typed", banking.SourceManual, 10, 1999, "Bakery", "bread rolls")
		assert.Empty(t, banking.SuspectedDuplicates([]banking.Transaction{a, b}))
	})
	t.Run("different IBANs", func(t *testing.T) {
		a, b := bare, short
		a.CounterpartyIBAN, b.CounterpartyIBAN = "NL91ABNA0417164300", "NL20INGB0001234567"
		assert.Empty(t, banking.SuspectedDuplicates([]banking.Transaction{a, b}))
	})
	t.Run("a strong pair is not weak", func(t *testing.T) {
		a := drow("api", banking.SourceAPI, 10, 1999, "", "")
		b := drow("typed", banking.SourceManual, 10, 1999, "", "")
		a.CounterpartyIBAN, b.CounterpartyIBAN = "NL91ABNA0417164300", "NL91ABNA0417164300"
		got := banking.SuspectedDuplicates([]banking.Transaction{a, b})
		if assert.Len(t, got, 1) {
			assert.Equal(t, banking.DuplicateSameIBAN, got[0].Reason)
			assert.False(t, got[0].Weak())
		}
	})
}
