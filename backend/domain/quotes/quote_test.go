package quotes_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/vat"
)

var now = time.Date(2026, 10, 23, 10, 0, 0, 0, time.UTC)

func line(sku string, qty, price int64) quotes.Line {
	return quotes.Line{ProductID: "p-" + sku, SKUID: sku, Quantity: qty, UnitPriceMinorUnits: price}
}

func validInput() quotes.Input {
	return quotes.Input{ReferenceText: "  Restaurant Sabor  ", DiscountBasisPoints: 3000, CurrencyCode: "EUR",
		Lines: []quotes.Line{line("s-1", 100, 871), line("s-2", 5, 1250)}}
}

func TestNewQuote(t *testing.T) {
	q, err := quotes.NewQuote("t-1", validInput(), "user-1", now)

	require.NoError(t, err)
	assert.Equal(t, "Restaurant Sabor", q.ReferenceText, "trimmed")
	assert.Equal(t, time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC), q.QuoteDate, "dated today unless chosen")
	assert.Nil(t, q.ValidUntil)
	assert.Equal(t, "t-1", q.TenantID)
	assert.Equal(t, "user-1", q.CreatedBy)
	assert.Equal(t, now, q.CreatedAt)
	assert.Equal(t, now, q.UpdatedAt)
	assert.Equal(t, int64(100*871+5*1250), q.Total())
}

func TestNewQuote_validation(t *testing.T) {
	cases := map[string]struct {
		edit func(*quotes.Input)
		want error
	}{
		"long reference": {func(in *quotes.Input) { in.ReferenceText = strings.Repeat("x", 201) }, quotes.ErrReferenceTooLong},
		"expires before date": {func(in *quotes.Input) {
			d, e := now.AddDate(0, 0, 5), now.AddDate(0, 0, 4)
			in.QuoteDate, in.ValidUntil = &d, &e
		}, quotes.ErrExpiresBeforeDate},
		"negative discount":  {func(in *quotes.Input) { in.DiscountBasisPoints = -1 }, quotes.ErrInvalidDiscount},
		"discount over 100%": {func(in *quotes.Input) { in.DiscountBasisPoints = 10001 }, quotes.ErrInvalidDiscount},
		"bad currency":       {func(in *quotes.Input) { in.CurrencyCode = "eu" }, quotes.ErrInvalidCurrency},
		"lines, no currency": {func(in *quotes.Input) { in.CurrencyCode = "" }, quotes.ErrInvalidCurrency},
		"negative quantity":  {func(in *quotes.Input) { in.Lines[0].Quantity = -1 }, quotes.ErrInvalidLine},
		"negative price":     {func(in *quotes.Input) { in.Lines[0].UnitPriceMinorUnits = -1 }, quotes.ErrInvalidLine},
		"line without sku":   {func(in *quotes.Input) { in.Lines[0].SKUID = "" }, quotes.ErrFreeLineNeedsDescription},
		"same sku twice":     {func(in *quotes.Input) { in.Lines[1].SKUID = in.Lines[0].SKUID }, quotes.ErrDuplicateLine},
		"too many lines": {func(in *quotes.Input) {
			in.Lines = make([]quotes.Line, quotes.MaxLines+1)
			for i := range in.Lines {
				in.Lines[i] = line(strings.Repeat("s", i+1), 1, 1)
			}
		}, quotes.ErrTooManyLines},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			in := validInput()
			c.edit(&in)
			_, err := quotes.NewQuote("t-1", in, "user-1", now)
			assert.ErrorIs(t, err, c.want)
		})
	}
}

func TestNewQuote_emptyQuoteWithoutCurrencyIsFine(t *testing.T) {
	_, err := quotes.NewQuote("t-1", quotes.Input{}, "", now)
	assert.NoError(t, err, "no reference, no lines: a quote just started")
}

func TestNewQuote_datesAndVATMode(t *testing.T) {
	in := validInput()
	date, until := time.Date(2026, 10, 20, 15, 0, 0, 0, time.UTC), time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	in.QuoteDate, in.ValidUntil, in.PricesIncludeTax = &date, &until, true

	q, err := quotes.NewQuote("t-1", in, "", now)

	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC), q.QuoteDate)
	assert.Equal(t, time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), *q.ValidUntil)
	assert.True(t, q.PricesIncludeTax)
}

func TestQuoteRevise_keepsTheDateWhenNoneIsSent(t *testing.T) {
	in := validInput()
	date := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	in.QuoteDate = &date
	q, err := quotes.NewQuote("t-1", in, "", now)
	require.NoError(t, err)

	require.NoError(t, q.Revise(validInput(), now.AddDate(0, 0, 3)))

	assert.Equal(t, date, q.QuoteDate)
}

func TestQuoteRevise_replacesContentKeepsIdentity(t *testing.T) {
	q, err := quotes.NewQuote("t-1", validInput(), "user-1", now)
	require.NoError(t, err)
	q.ID, q.Number = "q-1", 7
	later := now.Add(time.Hour)

	err = q.Revise(quotes.Input{ReferenceText: "Renamed", DiscountBasisPoints: 0, CurrencyCode: "EUR", Lines: []quotes.Line{line("s-3", 2, 500)}}, later)

	require.NoError(t, err)
	assert.Equal(t, "q-1", q.ID)
	assert.Equal(t, int64(7), q.Number)
	assert.Equal(t, now, q.CreatedAt)
	assert.Equal(t, later, q.UpdatedAt)
	assert.Equal(t, "Renamed", q.ReferenceText)
	assert.Equal(t, int64(1000), q.Total())
}

func TestQuoteRevise_invalidLeavesQuoteUntouched(t *testing.T) {
	q, err := quotes.NewQuote("t-1", validInput(), "user-1", now)
	require.NoError(t, err)

	err = q.Revise(quotes.Input{DiscountBasisPoints: -1}, now.Add(time.Hour))

	assert.ErrorIs(t, err, quotes.ErrInvalidDiscount)
	assert.Equal(t, "Restaurant Sabor", q.ReferenceText)
	assert.Len(t, q.Lines, 2)
}

func TestReference(t *testing.T) {
	assert.Equal(t, "Q-0007", quotes.Reference(7))
	assert.Equal(t, "Q-12345", quotes.Reference(12345))
}

func TestQuoteCustomer(t *testing.T) {
	id := "c-1"
	in := validInput()
	in.CustomerID = &id

	q, err := quotes.NewQuote("t-1", in, "user-1", now)
	require.NoError(t, err)
	assert.Equal(t, &quotes.CustomerRef{ID: "c-1"}, q.Customer)

	// Keeping the same customer keeps what was read about it.
	q.Customer.Name = "Ana Souza"
	require.NoError(t, q.Revise(in, now))
	assert.Equal(t, "Ana Souza", q.Customer.Name)

	blank := ""
	in.CustomerID = &blank
	require.NoError(t, q.Revise(in, now))
	assert.Nil(t, q.Customer, "a blank id means no customer")

	in.CustomerID = nil
	require.NoError(t, q.Revise(in, now))
	assert.Nil(t, q.Customer)
}

func freeLine(desc string, qty, price int64) quotes.Line {
	vat := "vat-21"
	return quotes.Line{Description: desc, Quantity: qty, UnitPriceMinorUnits: price, VATCodeID: &vat}
}

func TestNewQuote_freeLines(t *testing.T) {
	in := validInput()
	in.Lines = append(in.Lines, freeLine("  Installation  ", 1, 5000), freeLine("Travel", 2, 2500))

	q, err := quotes.NewQuote("t-1", in, "", now)

	require.NoError(t, err)
	require.Len(t, q.Lines, 4)
	assert.True(t, q.Lines[2].IsFree())
	assert.False(t, q.Lines[0].IsFree())
	assert.Equal(t, "Installation", q.Lines[2].Description, "trimmed")
	assert.Equal(t, int64(100*871+5*1250+5000+5000), q.Total())
}

func TestNewQuote_freeLineRules(t *testing.T) {
	cases := map[string]struct {
		line quotes.Line
		want error
	}{
		"no description": {freeLine(" ", 1, 100), quotes.ErrFreeLineNeedsDescription},
		"no VAT":         {quotes.Line{Description: "Travel", Quantity: 1, UnitPriceMinorUnits: 100}, quotes.ErrFreeLineNeedsVAT},
		"negative price": {freeLine("Travel", 1, -1), quotes.ErrInvalidLine},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			in := validInput()
			in.Lines = append(in.Lines, c.line)
			_, err := quotes.NewQuote("t-1", in, "", now)
			assert.ErrorIs(t, err, c.want)
		})
	}
}

func TestQuote_newIsADraftWithoutNumber(t *testing.T) {
	q, err := quotes.NewQuote("t-1", validInput(), "user-1", now)

	require.NoError(t, err)
	assert.True(t, q.IsDraft())
	assert.Zero(t, q.Number)
}

func TestQuote_Finalise(t *testing.T) {
	q, err := quotes.NewQuote("t-1", validInput(), "user-1", now)
	require.NoError(t, err)

	require.NoError(t, q.Finalise(7, now.Add(time.Hour)))

	assert.False(t, q.IsDraft())
	assert.Equal(t, int64(7), q.Number)
	assert.Equal(t, now.Add(time.Hour), q.UpdatedAt)
	assert.ErrorIs(t, q.Finalise(8, now), quotes.ErrAlreadyFinal)
	assert.Equal(t, int64(7), q.Number, "a final quote keeps its number")
}

func TestQuote_FinaliseNeedsALine(t *testing.T) {
	q, err := quotes.NewQuote("t-1", quotes.Input{}, "user-1", now)
	require.NoError(t, err)

	assert.ErrorIs(t, q.CanFinalise(), quotes.ErrEmptyQuote)
	assert.ErrorIs(t, q.Finalise(1, now), quotes.ErrEmptyQuote)
	assert.True(t, q.IsDraft())
}

func TestLine_VATRate(t *testing.T) {
	low, high := "vat-low", "vat-high"
	codes := []vat.Code{{ID: low, RateBasisPoints: 900}, {ID: high, RateBasisPoints: 2100, IsDefault: true}}

	product := quotes.Line{ProductID: "p", SKUID: "s"}
	assert.Equal(t, 900, product.VATRate(codes, 900), "a product line keeps its product's rate")

	product.VATCodeID = &high
	assert.Equal(t, 2100, product.VATRate(codes, 900), "its own VAT code wins over the product's")

	free := quotes.Line{Description: "Installation", VATCodeID: &low}
	assert.Equal(t, 900, free.VATRate(codes, 0))

	unknown := "gone"
	product.VATCodeID = &unknown
	assert.Equal(t, 900, product.VATRate(codes, 900), "an unknown code falls back to the product's rate")
}

func TestNewQuote_ProductLineKeepsItsOwnVATCodeAndCategory(t *testing.T) {
	code, account := "vat-low", "acc-1"
	in := validInput()
	in.Lines[0].VATCodeID, in.Lines[0].LedgerAccountID = &code, &account

	q, err := quotes.NewQuote("t-1", in, "user-1", now)

	require.NoError(t, err)
	assert.Equal(t, &code, q.Lines[0].VATCodeID)
	assert.Equal(t, &account, q.Lines[0].LedgerAccountID)
}
