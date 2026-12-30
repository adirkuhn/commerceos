package messagecenter

import (
	"html"
	"maps"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
)

// customerDefaults are the built-in customer messages: every default but
// the staff stock alerts.
func customerDefaults(t *testing.T) map[string]map[locale.Locale]TemplateText {
	t.Helper()
	out := map[string]map[locale.Locale]TemplateText{}
	for _, s := range defaultSpecs {
		out[s.key] = DefaultTexts(s.key)
	}
	require.Len(t, out, 13)
	return out
}

func sampleFor(t *testing.T, key string) map[string]any {
	t.Helper()
	for _, d := range DefaultTemplates(locale.English) {
		if d.Key == key {
			trigger, ok := TriggerFor(d.TriggerSubject)
			require.True(t, ok)
			data := trigger.SampleData()
			// The parcel's delivery time is not known: the layout alone.
			maps.Copy(data, map[string]any{"delivery_date": "", "delivery_from": "", "delivery_until": ""})
			return data
		}
	}
	t.Fatalf("no default %s", key)
	return nil
}

// #387: without a look of its own, every built-in customer email reads
// byte for byte as it did before.
func TestEmailLook_noneSetGivesTodaysEmails(t *testing.T) {
	before := textsIn(t, "testdata/customer_emails_before_387.json")
	for key, texts := range customerDefaults(t) {
		data := sampleFor(t, key)
		maps.Copy(data, EmailLook{}.Variables())
		for lang, now := range texts {
			assert.Equal(t, Render(before[key][lang].Body, data, html.EscapeString), Render(now.Body, data, html.EscapeString), "%s %s", key, lang)
			assert.Equal(t, Render(before[key][lang].TextBody, data, html.EscapeString), Render(now.TextBody, data, html.EscapeString), "%s %s", key, lang)
		}
	}
}

// The shop's colour heads every built-in customer email (and colours its
// buttons), its logo sits next to its name with the name as alt text.
func TestEmailLook_inEveryBuiltInCustomerEmail(t *testing.T) {
	look := EmailLook{Color: "#ffd60a", LogoURL: "https://cdn.example/t/message-images/logo.png"}
	for key, texts := range customerDefaults(t) {
		data := sampleFor(t, key)
		maps.Copy(data, look.Variables())
		for lang, text := range texts {
			got := Render(text.Body, data, html.EscapeString)
			assert.Contains(t, got, `background-color:#ffd60a;color:#111111;padding:20px 24px`, "%s %s", key, lang)
			assert.Contains(t, got, `<img src="https://cdn.example/t/message-images/logo.png" alt="Example Shop" height="40"`, "%s %s", key, lang)
			assert.NotContains(t, got, DefaultBrandColor, "%s %s", key, lang)
		}
	}
	data := sampleFor(t, DefaultShipmentDelivered)
	maps.Copy(data, look.Variables())
	got := Render(DefaultTexts(DefaultShipmentDelivered)[locale.Dutch].Body, data, html.EscapeString)
	assert.Contains(t, got, `style="display:inline-block;background-color:#ffd60a;color:#111111;text-decoration:none`, "the tracking button")
}
