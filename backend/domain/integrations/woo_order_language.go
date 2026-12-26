package integrations

import (
	"strings"

	"github.com/adirkuhn/commerceos/domain/locale"
)

// WooOrderLanguageMetaKey is the order meta a WooCommerce shop's
// translation plugin (cb-i18n) sends the language the order was placed in
// as. The plugin keeps it in _cb_lang, which the REST API does not return,
// and exposes it as this key.
const WooOrderLanguageMetaKey = "cb_lang"

// wooOrderLanguages are the plugin's language codes CommerceOS speaks.
var wooOrderLanguages = map[string]locale.Locale{
	"pt": locale.Portuguese,
	"nl": locale.Dutch,
	"en": locale.English,
}

// WooOrderLanguage is the language a Woo order was placed in, from its
// meta; "" (unknown) when the shop sends none or one CommerceOS does not
// speak. A missing key is never read as the plugin's default language:
// older plugin versions do not send it at all.
func WooOrderLanguage(meta []WooMetaData) locale.Locale {
	for _, m := range meta {
		if m.Key == WooOrderLanguageMetaKey {
			return wooOrderLanguages[strings.ToLower(strings.TrimSpace(m.Value))]
		}
	}
	return ""
}
