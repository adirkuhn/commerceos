package integrations_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

func TestWooImagesFingerprint(t *testing.T) {
	a := integrationsDomain.WooProductImage{MediaID: "m-1", URL: "https://cdn/a.webp", Alt: "A"}
	b := integrationsDomain.WooProductImage{MediaID: "m-2", URL: "https://cdn/b.webp", Alt: "B"}
	ab := integrationsDomain.WooImagesFingerprint([]integrationsDomain.WooProductImage{a, b})

	assert.Equal(t, ab, integrationsDomain.WooImagesFingerprint([]integrationsDomain.WooProductImage{a, b}), "stable")
	assert.NotEqual(t, ab, integrationsDomain.WooImagesFingerprint([]integrationsDomain.WooProductImage{b, a}), "order")
	renamed := b
	renamed.Alt = "B2"
	assert.NotEqual(t, ab, integrationsDomain.WooImagesFingerprint([]integrationsDomain.WooProductImage{a, renamed}), "alt text")
	withID := a
	withID.ID = 31
	assert.Equal(t, ab, integrationsDomain.WooImagesFingerprint([]integrationsDomain.WooProductImage{withID, b}), "the shop's id is not what the product shows")
	moved := a
	moved.URL = "https://other-cdn/a.webp"
	assert.Equal(t, ab, integrationsDomain.WooImagesFingerprint([]integrationsDomain.WooProductImage{moved, b}), "a media item is itself wherever it is stored")
	assert.Equal(t, "", integrationsDomain.WooImagesFingerprint(nil), "no images")
}

// WordPress keeps the uploaded file's name, adding -<n> for a copy and
// -scaled for a large original.
func TestWooImageIsFile(t *testing.T) {
	media := "https://cdn.example/t-1/0b6c3c2e-9f1a-4d55-a7c1-2b8f3e2d1a90.webp"
	for src, want := range map[string]bool{
		"https://shop.example/wp-content/uploads/2026/12/0b6c3c2e-9f1a-4d55-a7c1-2b8f3e2d1a90.webp":          true,
		"https://shop.example/wp-content/uploads/2026/12/0b6c3c2e-9f1a-4d55-a7c1-2b8f3e2d1a90-3.webp":        true,
		"https://shop.example/wp-content/uploads/2026/12/0b6c3c2e-9f1a-4d55-a7c1-2b8f3e2d1a90-scaled.webp":   true,
		"https://shop.example/wp-content/uploads/2026/12/0b6c3c2e-9f1a-4d55-a7c1-2b8f3e2d1a90-12-scaled.jpg": true,
		"https://shop.example/wp-content/uploads/2026/12/0b6c3c2e-9f1a-4d55-a7c1-2b8f3e2d1a90-300x300.webp":  false,
		"https://shop.example/wp-content/uploads/2026/12/1b6c3c2e-9f1a-4d55-a7c1-2b8f3e2d1a90.webp":          false,
		"https://shop.example/wp-content/uploads/2026/12/x0b6c3c2e-9f1a-4d55-a7c1-2b8f3e2d1a90.webp":         false,
		"": false,
	} {
		assert.Equal(t, want, integrationsDomain.WooImageIsFile(src, media), src)
	}
	assert.False(t, integrationsDomain.WooImageIsFile("https://shop.example/a.webp", ""), "no media file")
}
