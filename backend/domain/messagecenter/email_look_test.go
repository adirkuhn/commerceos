package messagecenter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidBrandColor(t *testing.T) {
	for _, ok := range []string{"#1f2937", "#FFFFFF", "#00a86b"} {
		assert.True(t, ValidBrandColor(ok), ok)
	}
	for _, bad := range []string{"", "1f2937", "#fff", "#1f29377", "#gggggg", "red", "#1f2937;background:url(x)", "#1f2937\"", " #1f2937"} {
		assert.False(t, ValidBrandColor(bad), bad)
	}
}

// Text on the main colour stays readable: white on dark, dark on light.
func TestTextColorOn(t *testing.T) {
	assert.Equal(t, "#ffffff", TextColorOn("#1f2937"))
	assert.Equal(t, "#ffffff", TextColorOn("#0055aa"))
	assert.Equal(t, "#ffffff", TextColorOn("#d62828"))
	assert.Equal(t, "#111111", TextColorOn("#ffd60a"), "yellow")
	assert.Equal(t, "#111111", TextColorOn("#ffffff"))
	assert.Equal(t, "#111111", TextColorOn("#7fdbff"), "light blue")
}

func TestEmailLook_Variables(t *testing.T) {
	assert.Equal(t, map[string]any{"brand_color": "#1f2937", "brand_text_color": "#ffffff", "store_logo_url": ""},
		EmailLook{}.Variables(), "nothing set: today's look")
	assert.Equal(t, map[string]any{"brand_color": "#ffd60a", "brand_text_color": "#111111", "store_logo_url": "https://cdn.example/logo.png"},
		EmailLook{Color: "#FFD60A", LogoURL: "https://cdn.example/logo.png"}.Variables())
	assert.Equal(t, "#1f2937", EmailLook{Color: "javascript:alert(1)"}.Variables()["brand_color"], "an invalid colour is never written")
}
