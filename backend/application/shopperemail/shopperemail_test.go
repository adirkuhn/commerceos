package shopperemail_test

import (
	"regexp"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/shopperemail"
	"github.com/adirkuhn/commerceos/domain/locale"
)

func TestEveryLanguageHasEveryTextWithTheSamePlaceholders(t *testing.T) {
	en := shopperemail.Texts(locale.English)
	placeholders := func(s string) []string {
		var out []string
		for _, m := range regexp.MustCompile(`\{\{(\w+)\}\}`).FindAllStringSubmatch(s, -1) {
			out = append(out, m[1])
		}
		sort.Strings(out)
		return out
	}
	for _, l := range []locale.Locale{locale.Portuguese, locale.Dutch} {
		texts := shopperemail.Texts(l)
		require.Len(t, texts, len(en), l)
		for key, text := range en {
			assert.NotEmpty(t, texts[key], "%s %s", l, key)
			assert.Equal(t, placeholders(text), placeholders(texts[key]), "%s %s", l, key)
		}
	}
}

func TestPaymentDescription(t *testing.T) {
	assert.Equal(t, "Order #1001", shopperemail.PaymentDescription(locale.English, "1001"))
	assert.Equal(t, "Pedido #1001", shopperemail.PaymentDescription(locale.Portuguese, "1001"))
	assert.Equal(t, "Bestelling #1001", shopperemail.PaymentDescription(locale.Dutch, "1001"))
	assert.Equal(t, "Order #1001", shopperemail.PaymentDescription("", "1001"))
}
