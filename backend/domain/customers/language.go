package customers

import "context"

// A customer has one language (Invoicing.Language, the document_language
// column): their invoices, quotes and messages are written in it. "" is
// none set -- documents then follow the shop's language, messages the
// language of the order they are about, else the shop's. Never guessed
// from the country. It follows the language of the customer's orders
// until staff set one by hand (#386).

// Why a customer's language changed -- data.reason of
// customers.customer.updated.
const (
	// LanguageSetByStaff: staff set it, for one or many customers.
	LanguageSetByStaff = "language_set"
	// LanguageFromOrder: the language of an order (placed in it, or chosen
	// for it in the shop later) became the customer's.
	LanguageFromOrder = "language_from_order"
	// LanguageFromMessage: staff chose a language for a message to the
	// customer (the packing review screen) and asked to remember it.
	LanguageFromMessage = "language_from_message"
)

// ValidLanguage reports whether l is a language a customer can have; ""
// (none set) is valid.
func ValidLanguage(l string) bool {
	return l == "" || isDocumentLanguage(l)
}

// LanguageChange is one customer whose language changed, and what it was.
type LanguageChange struct {
	ID     string
	Before string
}

// LanguageSetter changes customers' language. Runs in the caller's tenant
// transaction.
type LanguageSetter interface {
	// SetLanguages gives each of ids that exists language and returns
	// those whose language changed.
	SetLanguages(ctx context.Context, ids []string, language string) ([]LanguageChange, error)
	// FollowOrderLanguage gives customer id the language of their order --
	// what they chose in the shop -- when their language is none or came
	// from an order too, never when staff set it by hand (#386). Returns
	// the language before and whether it changed.
	FollowOrderLanguage(ctx context.Context, id, language string) (before string, changed bool, err error)
}

// ReplyLanguages are the languages a reply about a customer's WhatsApp
// number (the confirmation, STOP, the code, the link email) may go in
// (#386); "" is unknown.
type ReplyLanguages struct {
	// LinkOrder is the language of the order the link was made for.
	LinkOrder string
	// LatestOrder is that of the customer's latest order with one.
	LatestOrder string
	Customer    string
	Shop        string
}

// Resolve is the first known, in that order; "" (the texts' English) when
// none is.
func (l ReplyLanguages) Resolve() string {
	for _, lang := range []string{l.LinkOrder, l.LatestOrder, l.Customer, l.Shop} {
		if lang != "" && isDocumentLanguage(lang) {
			return lang
		}
	}
	return ""
}
