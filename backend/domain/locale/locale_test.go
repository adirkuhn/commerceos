package locale_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
)

func TestResolve(t *testing.T) {
	got, err := locale.Resolve("")
	require.NoError(t, err)
	assert.Equal(t, locale.English, got)

	for _, l := range []locale.Locale{"en", "pt-BR", "nl"} {
		got, err := locale.Resolve(l)
		require.NoError(t, err)
		assert.Equal(t, l, got)
	}
	for _, bad := range []locale.Locale{"pt", "EN", "de", "pt_BR"} {
		_, err := locale.Resolve(bad)
		assert.ErrorIs(t, err, locale.ErrUnsupported, string(bad))
	}
}

// #409: a language read from a customer or an order ("pt", "nl-BE",
// "PT-br") is the language CommerceOS speaks for it.
func TestOf_readsALanguageTagAsOneCommerceOSSpeaks(t *testing.T) {
	for in, want := range map[string]locale.Locale{
		"pt": locale.Portuguese, "pt-BR": locale.Portuguese, "PT-br": locale.Portuguese, "pt_PT": locale.Portuguese,
		"nl": locale.Dutch, "nl-BE": locale.Dutch, "en": locale.English, "en-GB": locale.English, "": "", "de": "", "  nl ": locale.Dutch,
	} {
		if got := locale.Of(in); got != want {
			t.Errorf("Of(%q) = %q, want %q", in, got, want)
		}
	}
}
