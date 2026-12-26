package messagecenter

import (
	"slices"

	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

// TranslationInput is a template's words in one more language (#297 part
// 4). Design nil keeps the stored design while Body is unchanged.
type TranslationInput struct {
	Subject  string
	Body     string
	TextBody string
	Design   *[]byte
}

// translationsOf checks and builds a template's other languages from in,
// keeping a language's design while its body is unchanged. own is the
// language of the template's own words; empty texts are missing
// languages.
func translationsOf(own locale.Locale, channels []messaging.Channel, in map[locale.Locale]TranslationInput, existing map[locale.Locale]mcDomain.TemplateText) (map[locale.Locale]mcDomain.TemplateText, error) {
	texts := make(map[locale.Locale]mcDomain.TemplateText, len(in))
	for l, t := range in {
		text := mcDomain.TemplateText{Subject: t.Subject, Body: t.Body, TextBody: t.TextBody}
		switch {
		case t.Design != nil:
			text.Design = *t.Design
		case existing[l].Body == t.Body:
			text.Design = existing[l].Design
		}
		texts[l] = text
	}
	return mcDomain.ValidTranslations(own, channels, texts)
}

// languagesWithWords is every language a template has words in, for its
// events.
func languagesWithWords(t mcDomain.MessageTemplate) []string {
	var out []string
	if t.TextLanguage != "" && !t.Text().IsEmpty() {
		out = append(out, string(t.TextLanguage))
	}
	for l, text := range t.Translations {
		if !text.IsEmpty() {
			out = append(out, string(l))
		}
	}
	slices.Sort(out)
	return out
}

// ownLanguage is the language a template's words are in: the one asked
// for, else the template's own, else the shop's.
func ownLanguage(asked, existing, shop locale.Locale) (locale.Locale, error) {
	switch {
	case asked != "" && !asked.Valid():
		return "", mcDomain.ErrTemplateLanguageInvalid
	case asked != "":
		return asked, nil
	case existing != "":
		return existing, nil
	}
	return shop.OrDefault(), nil
}

// translationsDigest is a template's other languages' words for its
// events: subject, body and text per language (not the design).
func translationsDigest(tr map[locale.Locale]mcDomain.TemplateText) map[string]map[string]string {
	out := map[string]map[string]string{}
	for l, t := range tr {
		if !t.IsEmpty() {
			out[string(l)] = map[string]string{"subject": t.Subject, "body": t.Body, "text_body": t.TextBody, "has_design": hasDesign(t.Design)}
		}
	}
	return out
}

func hasDesign(d []byte) string {
	if len(d) > 0 {
		return "yes"
	}
	return "no"
}
