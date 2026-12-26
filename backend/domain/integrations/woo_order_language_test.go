package integrations_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/locale"
)

// The shop's translation plugin (cb-i18n) sends the checkout language as
// order meta cb_lang, in its own codes. An order without it is unknown:
// older plugin versions do not send it, so its absence says nothing.
func TestWooOrderLanguage(t *testing.T) {
	for _, tc := range []struct {
		name string
		meta []integrations.WooMetaData
		want locale.Locale
	}{
		{"portuguese", []integrations.WooMetaData{{Key: "cb_lang", Value: "pt"}}, locale.Portuguese},
		{"dutch", []integrations.WooMetaData{{Key: "cb_lang", Value: "nl"}}, locale.Dutch},
		{"english", []integrations.WooMetaData{{Key: "cb_lang", Value: "en"}}, locale.English},
		{"spaces and capitals", []integrations.WooMetaData{{Key: "cb_lang", Value: " NL "}}, locale.Dutch},
		{"a language CommerceOS does not speak", []integrations.WooMetaData{{Key: "cb_lang", Value: "de"}}, ""},
		{"empty", []integrations.WooMetaData{{Key: "cb_lang", Value: ""}}, ""},
		{"absent: not assumed Portuguese", []integrations.WooMetaData{{Key: "_billing_vat", Value: "NL000099998B57"}}, ""},
		{"no meta", nil, ""},
		{"the plugin's private key is not read", []integrations.WooMetaData{{Key: "_cb_lang", Value: "nl"}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, integrations.WooOrderLanguage(tc.meta))
		})
	}
}
