package messagecenter_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/locale"
	mc "github.com/adirkuhn/commerceos/domain/messagecenter"
)

// The first language known: staff's choice for this message, the order's
// (the one the customer bought in, #386), the customer's, the shop's.
func TestLanguageChoice_Resolve(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    mc.LanguageChoice
		want locale.Locale
	}{
		{"staff chose one", mc.LanguageChoice{Chosen: "nl", Customer: "en", Order: "pt-BR", Shop: "pt-BR"}, locale.Dutch},
		{"the order's before the customer's", mc.LanguageChoice{Customer: "en", Order: "nl", Shop: "pt-BR"}, locale.Dutch},
		{"an order without a language: the customer's", mc.LanguageChoice{Customer: "en", Shop: "pt-BR"}, locale.English},
		{"a customer without a language: the order's", mc.LanguageChoice{Order: "nl", Shop: "pt-BR"}, locale.Dutch},
		{"an order without a customer: the order's", mc.LanguageChoice{Order: "en", Shop: "nl"}, locale.English},
		{"nothing known: the shop's", mc.LanguageChoice{Shop: "pt-BR"}, locale.Portuguese},
		{"a shop that never set one: English", mc.LanguageChoice{}, locale.English},
		{"an unknown value is skipped", mc.LanguageChoice{Chosen: "de", Customer: "nl", Shop: "en"}, locale.Dutch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.c.Resolve())
		})
	}
}
