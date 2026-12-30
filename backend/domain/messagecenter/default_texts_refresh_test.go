package messagecenter

import (
	"encoding/json"
	"os"
	"strings"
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

// #406: an "Out for delivery" a shop never edited gets the words that say
// "today" only with a window for today; an edited one keeps its own.
func TestRefreshedDefaultText_givesUntouchedOutForDeliveryTheCarefulWords(t *testing.T) {
	before := textsIn(t, "testdata/out_for_delivery_before_406.json")[DefaultShipmentOutForDelivery]
	require.Len(t, before, 3)
	for lang, text := range before {
		got, ok := RefreshedDefaultText(DefaultShipmentOutForDelivery, text)
		require.True(t, ok, lang)
		assert.Equal(t, DefaultTexts(DefaultShipmentOutForDelivery)[lang], got, lang)
		assert.NotEqual(t, text, got, lang)

		edited := text
		edited.TextBody += " ours"
		_, ok = RefreshedDefaultText(DefaultShipmentOutForDelivery, edited)
		assert.False(t, ok, lang)
	}
	assert.Contains(t, TextRefreshKeys, OutForDeliveryTodayRefreshKey)
}

// #406: the built-in "Out for delivery" says "today" (in every language,
// subject, heading and text) only when delivery_today is set.
func TestOutForDelivery_saysTodayOnlyWithAWindowForToday(t *testing.T) {
	todayWords := map[locale.Locale][]string{
		locale.English:    {"today"},
		locale.Dutch:      {"vandaag"},
		locale.Portuguese: {"hoje"},
	}
	for lang, text := range DefaultTexts(DefaultShipmentOutForDelivery) {
		data := map[string]any{"order_number": "1001", "carrier": "DPD", "customer_first_name": "Ana", "store_name": "Shop",
			"brand_color": "#000", "brand_text_color": "#fff", "delivery_date": "", "delivery_from": "", "delivery_until": ""}
		noEscape := func(s string) string { return s }

		data["delivery_today"] = false
		for _, part := range []string{text.Subject, text.Body, text.TextBody} {
			got := strings.ToLower(Render(part, data, noEscape))
			for _, w := range todayWords[lang] {
				assert.NotContains(t, got, w, "%s without a window today", lang)
			}
			assert.NotContains(t, got, "{{", lang)
		}

		data["delivery_today"], data["delivery_from"], data["delivery_until"] = true, "17:15", "19:45"
		heading := strings.ToLower(Render(text.Body, data, noEscape))
		assert.Contains(t, heading, todayWords[lang][0], "%s with a window today", lang)
		assert.Contains(t, strings.ToLower(Render(text.TextBody, data, noEscape)), todayWords[lang][0], lang)
	}
}

// #407: an unedited "Ready at the pickup point" gets the words with the
// pickup point; an edited one keeps its own.
func TestRefreshedDefaultText_givesUntouchedPickupReadyThePickupPoint(t *testing.T) {
	before := textsIn(t, "testdata/pickup_ready_before_407.json")[DefaultShipmentPickupReady]
	require.Len(t, before, 3)
	for lang, text := range before {
		got, ok := RefreshedDefaultText(DefaultShipmentPickupReady, text)
		require.True(t, ok, lang)
		assert.Equal(t, DefaultTexts(DefaultShipmentPickupReady)[lang], got, lang)
		assert.NotEqual(t, text, got, lang)
		edited := text
		edited.Subject += "!"
		_, ok = RefreshedDefaultText(DefaultShipmentPickupReady, edited)
		assert.False(t, ok, lang)
	}
	assert.Equal(t, PickupPointRefreshKey, TextRefreshKeys[len(TextRefreshKeys)-1], "newest last")
}

// #407: with the pickup point, the message names it (email with a map
// link, WhatsApp on its own line); without, it reads as before: no empty
// line, no heading without a place.
func TestPickupReady_showsThePointOnlyWhenKnown(t *testing.T) {
	noEscape := func(s string) string { return s }
	for lang, text := range DefaultTexts(DefaultShipmentPickupReady) {
		data := map[string]any{"order_number": "1001", "carrier": "PostNL", "customer_first_name": "Ana", "store_name": "Shop",
			"brand_color": "#000", "brand_text_color": "#fff", "tracking_url": "https://t", "tracking_barcode": "3S",
			"pickup_name": "", "pickup_address": "", "pickup_map_url": ""}
		without := Render(text.TextBody, data, noEscape)
		assert.NotContains(t, without, "\n\n", lang)
		assert.NotContains(t, Render(text.Body, data, noEscape), "maps", lang)
		assert.NotContains(t, Render(text.Body, data, noEscape), "<strong></strong>", lang)

		data["pickup_name"], data["pickup_address"], data["pickup_map_url"] = "Corner shop", "Main street 12, 1234 AB ENSCHEDE", "https://www.google.com/maps/search/?api=1&query=x"
		body, whatsapp := Render(text.Body, data, noEscape), Render(text.TextBody, data, noEscape)
		for _, want := range []string{"Corner shop", "Main street 12, 1234 AB ENSCHEDE", "https://www.google.com/maps/search/"} {
			assert.Contains(t, body, want, lang)
		}
		assert.Contains(t, whatsapp, "Corner shop, Main street 12, 1234 AB ENSCHEDE\n", lang)
		assert.NotContains(t, body, "{{", lang)
	}
}
