package messagecenter

import (
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

// ErrTemplateLanguageInvalid: a template text in a language CommerceOS does
// not speak.
var ErrTemplateLanguageInvalid = errs.New("MESSAGE_TEMPLATE_LANGUAGE_INVALID", "template texts are in en, nl or pt-BR")

// TemplateText is a template's words in one language (#297 part 4): the
// email subject, body and its visual design, and the WhatsApp/SMS text.
type TemplateText struct {
	Subject  string
	Body     string
	TextBody string
	Design   []byte
}

// IsEmpty: no words at all -- the language is missing.
func (t TemplateText) IsEmpty() bool {
	return t.Subject == "" && t.Body == "" && t.TextBody == ""
}

// BodyFor is the body sent on ch: Body for email, TextBody (falling back
// to Body) for plain-text channels.
func (t TemplateText) BodyFor(ch messaging.Channel) string {
	if ch == messaging.ChannelEmail || t.TextBody == "" {
		return t.Body
	}
	return t.TextBody
}

// Covers reports whether the text has what a message on ch needs.
func (t TemplateText) Covers(ch messaging.Channel) bool {
	if ch == messaging.ChannelEmail {
		return t.Body != ""
	}
	return t.TextBody != "" || t.Body != ""
}

// Text is the template's words in its own language (TextLanguage).
func (t MessageTemplate) Text() TemplateText {
	return TemplateText{Subject: t.Subject, Body: t.Body, TextBody: t.TextBody, Design: t.Design}
}

// SetText puts text as the words in the template's own language.
func (t *MessageTemplate) SetText(text TemplateText) {
	t.Subject, t.Body, t.TextBody, t.Design = text.Subject, text.Body, text.TextBody, text.Design
}

// LanguageOf is the language the template's own words are in: its
// TextLanguage, or -- a template saved by a release before languages --
// the shop's.
func (t MessageTemplate) LanguageOf(shop locale.Locale) locale.Locale {
	if t.TextLanguage.Valid() {
		return t.TextLanguage
	}
	return shop.OrDefault()
}

// TextIn is the template's words in l, and whether it has them.
func (t MessageTemplate) TextIn(l, shop locale.Locale) (TemplateText, bool) {
	if l == t.LanguageOf(shop) {
		return t.Text(), !t.Text().IsEmpty()
	}
	text, ok := t.Translations[l]
	return text, ok && !text.IsEmpty()
}

// Texts is every language the template has words in, its own included.
func (t MessageTemplate) Texts(shop locale.Locale) map[locale.Locale]TemplateText {
	out := map[locale.Locale]TemplateText{}
	for _, l := range Languages {
		if text, ok := t.TextIn(l, shop); ok {
			out[l] = text
		}
	}
	return out
}

// Missing is every language the template has no words in.
func (t MessageTemplate) Missing(shop locale.Locale) []locale.Locale {
	var out []locale.Locale
	for _, l := range Languages {
		if _, ok := t.TextIn(l, shop); !ok {
			out = append(out, l)
		}
	}
	return out
}

// Languages are the languages a template can have words in, in the order
// the editor shows them.
var Languages = []locale.Locale{locale.English, locale.Dutch, locale.Portuguese}

// TextFor is the message on ch in want: the template's words in want when
// it has all a message on ch needs, else the whole message in the shop's
// language, else in the template's own -- never a mix of languages. used
// is the language the message is then written in (its amounts, dates and
// status names follow it too).
func (t MessageTemplate) TextFor(want, shop locale.Locale, ch messaging.Channel) (text TemplateText, used locale.Locale) {
	for _, l := range []locale.Locale{want, shop.OrDefault()} {
		if text, ok := t.TextIn(l, shop); ok && l.Valid() && text.Covers(ch) {
			return text, l
		}
	}
	return t.Text(), t.LanguageOf(shop)
}

// ValidTranslations checks translations: languages CommerceOS speaks, the
// template's own language left out (its words are the template's), each
// language with words having a body for each of channels. Empty texts are
// dropped (a missing language).
func ValidTranslations(own locale.Locale, channels []messaging.Channel, tr map[locale.Locale]TemplateText) (map[locale.Locale]TemplateText, error) {
	out := map[locale.Locale]TemplateText{}
	for l, text := range tr {
		if !l.Valid() {
			return nil, ErrTemplateLanguageInvalid
		}
		if l == own || text.IsEmpty() {
			continue
		}
		if err := ValidateContent(channels, text.Body, text.TextBody); err != nil {
			return nil, err
		}
		out[l] = text
	}
	return out, nil
}
