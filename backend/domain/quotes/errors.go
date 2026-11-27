package quotes

import "github.com/adirkuhn/commerceos/domain/errs"

var (
	ErrQuoteNotFound            = errs.New("QUOTE_NOT_FOUND", "quote not found")
	ErrReferenceTooLong         = errs.New("QUOTE_REFERENCE_TOO_LONG", "a quote's reference can be at most 200 characters")
	ErrExpiresBeforeDate        = errs.New("QUOTE_EXPIRES_BEFORE_DATE", "a quote cannot expire before its date")
	ErrInvalidDiscount          = errs.New("QUOTE_INVALID_DISCOUNT", "the discount must be between 0% and 100%")
	ErrInvalidCurrency          = errs.New("QUOTE_INVALID_CURRENCY", "the currency must be a three-letter code")
	ErrInvalidLine              = errs.New("QUOTE_INVALID_LINE", "every quote line needs a product, a quantity and a price of at least zero")
	ErrFreeLineNeedsDescription = errs.New("QUOTE_FREE_LINE_DESCRIPTION", "a free line needs a description")
	ErrFreeLineNeedsVAT         = errs.New("QUOTE_FREE_LINE_VAT", "a free line needs a VAT code")
	ErrDuplicateLine            = errs.New("QUOTE_DUPLICATE_LINE", "a product can be on a quote only once")
	ErrTooManyLines             = errs.New("QUOTE_TOO_MANY_LINES", "a quote can have at most 500 lines")
	ErrLineUnavailable          = errs.New("QUOTE_LINE_UNAVAILABLE", "a product on the quote is no longer active")
	ErrAlreadyFinal             = errs.New("QUOTE_ALREADY_FINAL", "the quote is already final")
	ErrEmptyQuote               = errs.New("QUOTE_EMPTY", "a quote needs at least one line to be made final")
	ErrQuoteIsDraft             = errs.New("QUOTE_IS_DRAFT", "make the quote final first")
	ErrNothingToOrder           = errs.New("QUOTE_NOTHING_TO_ORDER", "the quote has no line with a quantity to order")
)
