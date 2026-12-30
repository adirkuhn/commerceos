package messagecenter

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
)

// beforeSettlement is the built-in words a shop got before #335, as the
// release before it made them (testdata).
func beforeSettlement(t *testing.T) map[string]map[locale.Locale]TemplateText {
	return textsIn(t, "testdata/items_changed_before_335.json")
}

// beforeRefunds is the refund words a shop got before #342 (testdata).
func beforeRefunds(t *testing.T) map[string]map[locale.Locale]TemplateText {
	return textsIn(t, "testdata/refunds_before_342.json")
}

func textsIn(t *testing.T, path string) map[string]map[locale.Locale]TemplateText {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	var out map[string]map[locale.Locale]TemplateText
	require.NoError(t, json.Unmarshal(b, &out))
	return out
}

func TestRefreshedDefaultText_givesUntouchedCopiesTheNewWords(t *testing.T) {
	before := beforeSettlement(t)
	require.Len(t, before, 3)
	for key, texts := range beforeRefunds(t) {
		before[key] = texts
	}
	for key, texts := range before {
		require.Len(t, texts, 3, key)
		for lang, text := range texts {
			got, ok := RefreshedDefaultText(key, text)
			require.True(t, ok, "%s %s", key, lang)
			assert.Equal(t, DefaultTexts(key)[lang], got, "%s %s: in its own language", key, lang)
			assert.NotEqual(t, text, got, "%s %s", key, lang)
		}
	}
	assert.Len(t, previousDefaultTexts, 5)
}

func TestRefreshedDefaultText_keepsEditedWords(t *testing.T) {
	_, ok := RefreshedDefaultText(DefaultItemRefunded, DefaultTexts(DefaultItemRefunded)[locale.Dutch])
	assert.False(t, ok, "the current words need no refresh")

	old := beforeSettlement(t)[DefaultItemRefunded][locale.Dutch]
	edited := old
	edited.Subject += "!"
	_, ok = RefreshedDefaultText(DefaultItemRefunded, edited)
	assert.False(t, ok, "edited words are kept")

	designed := old
	designed.Design = []byte(`{}`)
	_, ok = RefreshedDefaultText(DefaultItemRefunded, designed)
	assert.False(t, ok, "a visual design of its own is kept")

	_, ok = RefreshedDefaultText(DefaultOrderStatus, old)
	assert.False(t, ok, "only for the default it was")
}

// #387: every built-in customer message a shop never edited gets the new
// layout and words; an edited one keeps its own.
func TestRefreshedDefaultText_givesUntouchedCustomerEmailsTheNewLook(t *testing.T) {
	before := textsIn(t, "testdata/customer_emails_before_387.json")
	require.Len(t, before, 13)
	for key, texts := range before {
		require.Len(t, texts, 3, key)
		for lang, text := range texts {
			got, ok := RefreshedDefaultText(key, text)
			require.True(t, ok, "%s %s", key, lang)
			assert.Equal(t, DefaultTexts(key)[lang], got, "%s %s", key, lang)
		}
		edited := texts[locale.English]
		edited.Body += "<p>ours</p>"
		_, ok := RefreshedDefaultText(key, edited)
		assert.False(t, ok, key)
	}
	assert.Contains(t, TextRefreshKeys, EmailLookRefreshKey)
}
