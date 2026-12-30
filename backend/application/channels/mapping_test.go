package channels

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

// TestWooImagesFromMedia_fallsBackToProductNameWhenAltTextEmpty is the fix
// for a Woo product image shipping with a blank alt attribute: a media row
// with no AltText set (the common case -- nothing prompts a merchant to
// fill it in on upload) used to send Alt: "" straight to Woo. Falling back
// to the product's own name keeps every synced image accessible/SEO-sane
// without forcing a manual edit on each one.
func TestWooImagesFromMedia_fallsBackToProductNameWhenAltTextEmpty(t *testing.T) {
	media := []pmsDomain.Media{
		{ID: "media-1", URL: "https://cdn.example.com/front.jpg", AltText: ""},
	}

	images := wooImagesFromMedia(media, "Carne Seca")

	require.Equal(t, []integrationsDomain.WooProductImage{
		{MediaID: "media-1", URL: "https://cdn.example.com/front.jpg", Alt: "Carne Seca"},
	}, images)
}

// TestWooImagesFromMedia_keepsExplicitAltText proves the fallback only
// fires on empty AltText -- an explicitly-set title is never overridden by
// the product name.
func TestWooImagesFromMedia_keepsExplicitAltText(t *testing.T) {
	media := []pmsDomain.Media{
		{ID: "media-1", URL: "https://cdn.example.com/front.jpg", AltText: "Front of the pack"},
	}

	images := wooImagesFromMedia(media, "Carne Seca")

	require.Equal(t, []integrationsDomain.WooProductImage{
		{MediaID: "media-1", URL: "https://cdn.example.com/front.jpg", Alt: "Front of the pack"},
	}, images)
}

// TestWooImagesFromMedia_appliesFallbackPerImage proves each image in a
// multi-image gallery gets its own alt resolved independently -- one
// missing title among several set ones doesn't fall back for the whole
// gallery, nor does the product name only apply to the first image.
func TestWooImagesFromMedia_appliesFallbackPerImage(t *testing.T) {
	media := []pmsDomain.Media{
		{ID: "media-1", URL: "https://cdn.example.com/front.jpg", AltText: "Front"},
		{ID: "media-2", URL: "https://cdn.example.com/back.jpg", AltText: ""},
	}

	images := wooImagesFromMedia(media, "Carne Seca")

	require.Equal(t, []integrationsDomain.WooProductImage{
		{MediaID: "media-1", URL: "https://cdn.example.com/front.jpg", Alt: "Front"},
		{MediaID: "media-2", URL: "https://cdn.example.com/back.jpg", Alt: "Carne Seca"},
	}, images)
}

func galleryMedia(n int) []pmsDomain.Media {
	media := make([]pmsDomain.Media, n)
	for i := range media {
		id := fmt.Sprintf("media-%d", i+1)
		media[i] = pmsDomain.Media{ID: id, URL: "https://cdn.example.com/" + id + ".jpg"}
	}
	return media
}

func picking(ids ...string) []pmsDomain.Variant {
	variants := make([]pmsDomain.Variant, len(ids))
	for i, id := range ids {
		variants[i].ID = fmt.Sprintf("v-%d", i+1)
		if id != "" {
			pick := id
			variants[i].FeaturedMediaID = &pick
		}
	}
	return variants
}

func urls(images []integrationsDomain.WooProductImage) []string {
	out := make([]string, len(images))
	for i, img := range images {
		out[i] = strings.TrimSuffix(strings.TrimPrefix(img.URL, "https://cdn.example.com/"), ".jpg")
	}
	return out
}

// #388: a variant sent as a product of its own shows only its own image,
// never its sisters'.
func TestWooGalleryForVariant_onlyTheVariantsOwnImages(t *testing.T) {
	for _, tc := range []struct {
		name     string
		media    int
		variants []pmsDomain.Variant
		variant  int
		want     []string
	}{
		{"its chosen image only", 3, picking("media-1", "media-2", "media-3"), 1, []string{"media-2"}},
		{"no choice: the images nobody else chose", 4, picking("media-1", "media-2", ""), 2, []string{"media-3", "media-4"}},
		{"a chosen image deleted: as without a choice", 3, picking("media-1", "media-9"), 1, []string{"media-2", "media-3"}},
		{"nothing left: the product's first image", 2, picking("media-1", "media-2", ""), 2, []string{"media-1"}},
		{"a single variant keeps the whole gallery, its image first", 3, picking("media-3"), 0, []string{"media-3", "media-1", "media-2"}},
		{"a single variant without a choice keeps the gallery", 2, picking(""), 0, []string{"media-1", "media-2"}},
		{"no images", 0, picking("", ""), 0, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := wooGallery{media: galleryMedia(tc.media), variants: tc.variants, productName: "Carne Seca"}

			got := g.forVariant(tc.variants[tc.variant])

			require.Equal(t, tc.want, urls(got))
		})
	}
}

func TestWooGalleryAll_keepsTheWholeGalleryForAVariableProduct(t *testing.T) {
	g := wooGallery{media: galleryMedia(3), variants: picking("media-3", "media-2"), productName: "Carne Seca"}

	require.Equal(t, []string{"media-1", "media-2", "media-3"}, urls(g.all()))
	require.Equal(t, "Carne Seca", g.all()[0].Alt)
}
