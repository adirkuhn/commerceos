package workflows

import "github.com/adirkuhn/commerceos/domain/errs"

const (
	// MaxQuoteLinkDays bounds how long a quote's online link stays valid.
	MaxQuoteLinkDays = 365
	// StandardQuoteLinkDays is how long it stays valid unless set.
	StandardQuoteLinkDays = 30
)

var (
	ErrInvalidQuoteLinkDays = errs.New("WORKFLOW_INVALID_QUOTE_LINK_DAYS", "a quote's online link stays valid 1 to 365 days")
	ErrQuoteOrderWarehouse  = errs.New("WORKFLOW_QUOTE_ORDER_WAREHOUSE", "pick the warehouse orders from accepted quotes take their stock from")
)

// Quote placeholders: the values a quote's email can name.
const (
	PQuoteNumber Placeholder = "quote_number"
	PQuoteDate   Placeholder = "quote_date"
	PValidUntil  Placeholder = "valid_until"
	// PLink is the address where the customer answers the quote.
	PLink Placeholder = "link"
)

// QuotePlaceholders are the values a quote's email can name.
var QuotePlaceholders = []Placeholder{PQuoteNumber, PQuoteDate, PValidUntil, PAmount, PCompany, PCustomer, PLink}

// UnknownQuote is the names in braces in a quote's email that are no
// placeholder of it, each once, in order.
func UnknownQuote(text string) []string { return unknownIn(text, QuotePlaceholders) }

// QuoteSettings is how a workflow's quotes are answered online.
type QuoteSettings struct {
	// Signing lets the customer accept (with a drawn signature) or
	// decline a quote through a link in its email. Off by default.
	Signing bool
	// LinkDays is how long that link stays valid.
	LinkDays int
	// ShopSignsFirst lets the shop sign a quote before sending it; its
	// signature shows once the customer signed too.
	ShopSignsFirst bool
	// AutoOrder makes a sales order of a quote as soon as it is accepted,
	// with its stock from OrderWarehouseID.
	AutoOrder        bool
	OrderWarehouseID *string
}

// StandardQuoteSettings is how quotes are answered unless a workflow says
// otherwise: not online.
var StandardQuoteSettings = QuoteSettings{LinkDays: StandardQuoteLinkDays}

func (q QuoteSettings) check() (QuoteSettings, error) {
	if q.LinkDays < 1 || q.LinkDays > MaxQuoteLinkDays {
		return q, ErrInvalidQuoteLinkDays
	}
	if q.OrderWarehouseID != nil && *q.OrderWarehouseID == "" {
		q.OrderWarehouseID = nil
	}
	if q.AutoOrder && q.OrderWarehouseID == nil {
		return q, ErrQuoteOrderWarehouse
	}
	return q, nil
}

// standardQuoteEmailSubjects and standardQuoteEmailBodies are the email a
// quote is sent with to be answered online, when its workflow has none of
// its own in a language. The link itself is added below the text.
var (
	standardQuoteEmailSubjects = map[string]string{
		"en":    "Quote {quote_number} from {company}",
		"nl":    "Offerte {quote_number} van {company}",
		"pt-BR": "Orçamento {quote_number} de {company}",
	}
	standardQuoteEmailBodies = map[string]string{
		"en": "Hello,\n\nHere is quote {quote_number} for {amount}. Open it with the link below to read it, " +
			"and to accept it with your signature or let us know it is not for you.\n\nKind regards,\n{company}",
		"nl": "Hallo,\n\nHierbij offerte {quote_number} voor {amount}. Via de link hieronder kun je hem bekijken " +
			"en met je handtekening akkoord geven, of laten weten dat hij niet past.\n\nMet vriendelijke groet,\n{company}",
		"pt-BR": "Olá,\n\nSegue o orçamento {quote_number} no valor de {amount}. Abra-o pelo link abaixo para lê-lo " +
			"e aceitá-lo com a sua assinatura, ou nos dizer que não é para você.\n\nAtenciosamente,\n{company}",
	}
)

// OwnQuoteEmail reports whether the workflow wrote its own subject or
// message for quotes to answer online in lang; else they go with the
// Message Center's template (#409).
func (w Workflow) OwnQuoteEmail(lang string) bool {
	return w.QuoteEmailSubjects[lang] != "" || w.QuoteEmailBodies[lang] != ""
}

// QuoteEmailSubject is the subject its quotes are sent with to be answered
// online in lang: its own, else the standard one.
func (w Workflow) QuoteEmailSubject(lang string) string {
	if t := w.QuoteEmailSubjects[lang]; t != "" {
		return t
	}
	return inLanguage(standardQuoteEmailSubjects, lang)
}

// QuoteEmailBody is the message its quotes are sent with to be answered
// online in lang: its own, else the standard one.
func (w Workflow) QuoteEmailBody(lang string) string {
	if t := w.QuoteEmailBodies[lang]; t != "" {
		return t
	}
	return inLanguage(standardQuoteEmailBodies, lang)
}
