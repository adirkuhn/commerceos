package layouts

import "github.com/adirkuhn/commerceos/domain/errs"

var (
	ErrInvalidLogoSize = errs.New("LAYOUT_INVALID_LOGO_SIZE", "a logo is small, medium or large")
	ErrInvalidTextSize = errs.New("LAYOUT_INVALID_TEXT_SIZE", "text is small, normal or large")
	ErrInvalidDetail   = errs.New("LAYOUT_INVALID_DETAIL", "unknown company detail")
	ErrInvalidFact     = errs.New("LAYOUT_INVALID_FACT", "unknown document fact")
)

// LogoSize is how large the logo prints.
type LogoSize string

const (
	LogoSmall  LogoSize = "small"
	LogoMedium LogoSize = "medium"
	LogoLarge  LogoSize = "large"
)

// TextSize is how large the document's text prints.
type TextSize string

const (
	TextSmall  TextSize = "small"
	TextNormal TextSize = "normal"
	TextLarge  TextSize = "large"
)

// SenderDetail is one of the shop's details printed under its name.
type SenderDetail string

const (
	DetailCoC     SenderDetail = "coc"
	DetailVAT     SenderDetail = "vat"
	DetailIBAN    SenderDetail = "iban"
	DetailBIC     SenderDetail = "bic"
	DetailEmail   SenderDetail = "email"
	DetailPhone   SenderDetail = "phone"
	DetailWebsite SenderDetail = "website"
)

// SenderDetails are the details a layout can leave out, in print order.
var SenderDetails = []SenderDetail{DetailEmail, DetailPhone, DetailWebsite, DetailCoC, DetailVAT, DetailIBAN, DetailBIC}

// Fact is one of the document's facts in the row under its title; the
// document's date always shows.
type Fact string

const (
	FactDueDate    Fact = "due_date"
	FactValidUntil Fact = "valid_until"
	FactReference  Fact = "reference"
	FactCredits    Fact = "credits"
)

// Facts are the facts a layout can leave out, in print order.
var Facts = []Fact{FactDueDate, FactValidUntil, FactCredits, FactReference}

// ShowsDetail reports whether the layout prints the shop's detail.
func (l Layout) ShowsDetail(d SenderDetail) bool { return !contains(l.HiddenDetails, d) }

// ShowsFact reports whether the layout prints the fact.
func (l Layout) ShowsFact(f Fact) bool { return !contains(l.HiddenFacts, f) }

// ShowsPaymentText reports whether an invoice asks how to pay at its end.
func (l Layout) ShowsPaymentText() bool { return !l.HidePaymentText }

// options checks and tidies the input's print options: empty sizes take
// the defaults; hidden details and facts are kept once, in print order.
func options(in Input) (LogoSize, TextSize, []SenderDetail, []Fact, error) {
	logo, text := in.LogoSize, in.TextSize
	if logo == "" {
		logo = LogoMedium
	}
	if text == "" {
		text = TextNormal
	}
	if logo != LogoSmall && logo != LogoMedium && logo != LogoLarge {
		return "", "", nil, nil, ErrInvalidLogoSize
	}
	if text != TextSmall && text != TextNormal && text != TextLarge {
		return "", "", nil, nil, ErrInvalidTextSize
	}
	details, ok := subset(in.HiddenDetails, SenderDetails)
	if !ok {
		return "", "", nil, nil, ErrInvalidDetail
	}
	facts, ok := subset(in.HiddenFacts, Facts)
	if !ok {
		return "", "", nil, nil, ErrInvalidFact
	}
	return logo, text, details, facts, nil
}

// subset is picked in all's order, each once; false when picked holds
// something all does not.
func subset[T comparable](picked, all []T) ([]T, bool) {
	for _, p := range picked {
		if !contains(all, p) {
			return nil, false
		}
	}
	out := []T{}
	for _, a := range all {
		if contains(picked, a) {
			out = append(out, a)
		}
	}
	return out, true
}

func contains[T comparable](list []T, v T) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
