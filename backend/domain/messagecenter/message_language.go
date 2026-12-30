package messagecenter

import "github.com/adirkuhn/commerceos/domain/locale"

// LanguageChoice is what decides the language a customer's message is
// written in (#297 part 4).
type LanguageChoice struct {
	// Chosen is the language staff chose for this message (the packing
	// review screen); "" none.
	Chosen locale.Locale
	// Order is the language the order was placed in (or the customer later
	// chose for it in the shop); "" unknown.
	Order locale.Locale
	// Customer is the customer's own language; "" none set.
	Customer locale.Locale
	// Shop is the shop's language.
	Shop locale.Locale
}

// Resolve is the first one known, in that order -- never guessed (not
// from the country either). The order's comes before the customer's: a
// message about an order is in the language that order was bought in
// (#386), the customer's own is for what no order names. Whether the template has words in it is
// MessageTemplate.TextFor's to decide.
func (c LanguageChoice) Resolve() locale.Locale {
	for _, l := range []locale.Locale{c.Chosen, c.Order, c.Customer} {
		if l.Valid() {
			return l
		}
	}
	return c.Shop.OrDefault()
}
