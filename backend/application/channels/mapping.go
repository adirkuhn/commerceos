package channels

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

// productMediaLister is the one method PushProductToWooUseCase and
// SyncProductToChannelsUseCase need to fetch a product's image gallery
// (ISP) -- matches pmsDomain.MediaRepository.ListByProduct.
type productMediaLister interface {
	ListByProduct(ctx context.Context, productID string) ([]pmsDomain.Media, error)
}

// wooImagesFromMedia maps a product's media rows (already ordered
// position asc by MediaRepo.ListByProduct) to the WooProduct.Images shape
// -- array order is what Woo treats as the gallery order, so the lowest
// Position (CommerceOS's own "featured" convention) lands first. Woo
// variations never carry their own images (they inherit the parent
// product's), so this is only ever used to build a product-level
// WooProduct, never a WooVariation.
//
// A media row with no AltText set falls back to productName -- nothing in
// the upload flow prompts a merchant to fill in a title, so most images
// would otherwise ship to Woo with a blank alt attribute.
func wooImagesFromMedia(media []pmsDomain.Media, productName string) []integrationsDomain.WooProductImage {
	images := make([]integrationsDomain.WooProductImage, len(media))
	for i, m := range media {
		alt := m.AltText
		if alt == "" {
			alt = productName
		}
		images[i] = integrationsDomain.WooProductImage{MediaID: m.ID, URL: m.URL, Alt: alt}
	}
	return images
}

// wooGallery is a product's images, to be sent as a whole (a variable
// product's parent) or as one variant's own (a variant pushed as a
// product of its own, or a product's single variant).
type wooGallery struct {
	media []pmsDomain.Media
	// variants are all the product's variants: their chosen images are
	// theirs alone (#388).
	variants    []pmsDomain.Variant
	productName string
}

func (g wooGallery) all() []integrationsDomain.WooProductImage {
	return wooImagesFromMedia(g.media, g.productName)
}

// forVariant is the images of v sent as a Woo product of its own (#388).
// A product's single variant keeps the whole gallery, its chosen image
// first. One of several shows only its chosen image; without one (or one
// no longer among the media) the images no other variant chose, else the
// product's first: a customer never sees a sister variant's picture and
// thinks it can be chosen there.
func (g wooGallery) forVariant(v pmsDomain.Variant) []integrationsDomain.WooProductImage {
	picked := g.chosen(v)
	if len(g.variants) <= 1 {
		return wooImagesFromMedia(leading(g.media, picked), g.productName)
	}
	if picked != nil {
		return wooImagesFromMedia([]pmsDomain.Media{*picked}, g.productName)
	}
	return wooImagesFromMedia(g.unchosen(v), g.productName)
}

// chosen is v's chosen image among the product's media; nil none.
func (g wooGallery) chosen(v pmsDomain.Variant) *pmsDomain.Media {
	if v.FeaturedMediaID == nil {
		return nil
	}
	for i := range g.media {
		if g.media[i].ID == *v.FeaturedMediaID {
			return &g.media[i]
		}
	}
	return nil
}

// unchosen is the media no variant but v chose; the first image when
// every one is chosen.
func (g wooGallery) unchosen(v pmsDomain.Variant) []pmsDomain.Media {
	taken := map[string]bool{}
	for _, other := range g.variants {
		if other.ID != v.ID && other.FeaturedMediaID != nil {
			taken[*other.FeaturedMediaID] = true
		}
	}
	var out []pmsDomain.Media
	for _, m := range g.media {
		if !taken[m.ID] {
			out = append(out, m)
		}
	}
	if len(out) == 0 && len(g.media) > 0 {
		return g.media[:1]
	}
	return out
}

// leading is media with first (when given) moved to the front.
func leading(media []pmsDomain.Media, first *pmsDomain.Media) []pmsDomain.Media {
	if first == nil {
		return media
	}
	out := append(make([]pmsDomain.Media, 0, len(media)), *first)
	for _, m := range media {
		if m.ID != first.ID {
			out = append(out, m)
		}
	}
	return out
}

// MapWooStatus maps a WooCommerce product status to our own. publish is the
// only unambiguous "live" state; pending/draft are still being worked on
// (draft); private/trash are intentionally hidden (archived). Anything
// unrecognized defaults to draft rather than active, so an import never
// silently makes something unexpectedly live.
func MapWooStatus(wooStatus string) pmsDomain.ProductStatus {
	switch wooStatus {
	case "publish":
		return pmsDomain.ProductStatusActive
	case "private", "trash":
		return pmsDomain.ProductStatusArchived
	default:
		return pmsDomain.ProductStatusDraft
	}
}

// ShouldImportWooProductType reports whether this phase's importer handles
// a given WooCommerce product type. Only "simple" products map cleanly onto
// today's Product->Variant->SKU model; variable products need per-variation
// API calls and grouped/external products don't have their own price/stock
// at all — deliberately out of scope rather than imported half-correctly.
func ShouldImportWooProductType(wooType string) bool {
	return wooType == "simple"
}

// ParseWooPriceToMinorUnits converts a WooCommerce decimal price string
// (e.g. "1.49") to integer minor units (149). An empty string means "no
// price set" and maps to 0, not an error.
//
// Deliberately does not go through strconv.ParseFloat/float64: a decimal
// like "1.005" isn't exactly representable in binary floating point (it's
// actually stored as ~1.00499999999999989...), which rounds to the wrong
// cent for currency. Parsed as an exact decimal string instead.
func ParseWooPriceToMinorUnits(price string) (int64, error) {
	if price == "" {
		return 0, nil
	}
	neg := strings.HasPrefix(price, "-")
	s := strings.TrimPrefix(price, "-")

	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	wholeUnits, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parseWooPriceToMinorUnits: invalid price %q", price)
	}

	for _, r := range frac {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("parseWooPriceToMinorUnits: invalid price %q", price)
		}
	}
	for len(frac) < 3 {
		frac += "0"
	}
	cents, _ := strconv.ParseInt(frac[:2], 10, 64)
	if frac[2] >= '5' {
		cents++
	}

	total := wholeUnits*100 + cents
	if neg {
		total = -total
	}
	return total, nil
}

// HumanizeWooTaxClassSlug turns a WooCommerce tax_class slug into a
// display name for the domain/tax.TaxClass CommerceOS creates/reuses for
// it -- "" and "standard" (Woo uses "" on products, "standard" on its
// /wc/v3/taxes rate rows, for the same class) both mean Woo's own Standard
// rate; anything else is title-cased word-by-word ("reduced-rate" ->
// "Reduced Rate").
func HumanizeWooTaxClassSlug(slug string) string {
	if slug == "" || slug == "standard" {
		return "Standard"
	}
	words := strings.Split(slug, "-")
	for i, w := range words {
		if w == "" {
			continue
		}
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// MapCommerceStatusToWoo is the push-direction inverse of MapWooStatus.
// Not a perfect round-trip (Woo's pending/trash both collapse from draft/
// archived on import) — pushing a CommerceOS product always produces one of
// Woo's three primary states.
func MapCommerceStatusToWoo(status pmsDomain.ProductStatus) string {
	switch status {
	case pmsDomain.ProductStatusActive:
		return "publish"
	case pmsDomain.ProductStatusArchived:
		return "private"
	default:
		return "draft"
	}
}

// wooWeightToGrams/wooLengthToMM are the store's configured unit -> our
// fixed unit, per WooCommerce's own settings option values
// (woocommerce_weight_unit: kg/g/lbs/oz; woocommerce_dimension_unit:
// m/cm/mm/in/yd).
var wooWeightToGrams = map[string]float64{
	"kg": 1000, "g": 1, "lbs": 453.59237, "oz": 28.349523125,
}
var wooLengthToMM = map[string]float64{
	"m": 1000, "cm": 10, "mm": 1, "in": 25.4, "yd": 914.4,
}

// convertWooWeight converts a WooCommerce weight string (in the store's
// configured unit) to whole grams. Returns nil if the value is empty or the
// unit isn't one WooCommerce actually uses — never guesses a unit, since
// importing "0.5" as 0.5g instead of 0.5kg would silently import a value
// 1000x too small.
func convertWooWeight(value, unit string) *int64 {
	return convertWooMeasurement(value, unit, wooWeightToGrams)
}

// convertWooLength converts a WooCommerce length/width/height string (in
// the store's configured unit) to whole millimeters. Same "never guess a
// unit" reasoning as convertWooWeight.
func convertWooLength(value, unit string) *int64 {
	return convertWooMeasurement(value, unit, wooLengthToMM)
}

func convertWooMeasurement(value, unit string, unitToBase map[string]float64) *int64 {
	if value == "" {
		return nil
	}
	factor, ok := unitToBase[unit]
	if !ok {
		return nil
	}
	f, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return nil
	}
	grams := int64(f*factor + 0.5) // round to nearest, f/factor always >= 0 for a real product
	return &grams
}

// gramsToWooWeight/mmToWooLength are the export-direction inverse of
// convertWooWeight/convertWooLength — our fixed unit -> the store's
// configured unit, as a decimal string Woo's API accepts. Same "never guess
// a unit" reasoning: an unrecognized/unknown store unit returns ok=false
// rather than silently picking one.
func gramsToWooWeight(grams int64, unit string) (string, bool) {
	return convertToWooMeasurement(grams, unit, wooWeightToGrams)
}

func mmToWooLength(mm int64, unit string) (string, bool) {
	return convertToWooMeasurement(mm, unit, wooLengthToMM)
}

func convertToWooMeasurement(base int64, unit string, unitToBase map[string]float64) (string, bool) {
	factor, ok := unitToBase[unit]
	if !ok {
		return "", false
	}
	return strconv.FormatFloat(float64(base)/factor, 'f', -1, 64), true
}

// FormatMinorUnitsAsWooPrice is the push-direction inverse of
// ParseWooPriceToMinorUnits — formats minor units (149) as the decimal
// string WooCommerce expects ("1.49"). Also avoids float64: dividing by 100
// in floating point can reintroduce the same representability issue
// ParseWooPriceToMinorUnits was written to avoid.
func FormatMinorUnitsAsWooPrice(minorUnits int64) string {
	neg := minorUnits < 0
	if neg {
		minorUnits = -minorUnits
	}
	whole := minorUnits / 100
	cents := minorUnits % 100
	sign := ""
	if neg {
		sign = "-"
	}
	return fmt.Sprintf("%s%d.%02d", sign, whole, cents)
}

// WooSaleFields formats a SKU's SalePriceMinorUnits/SaleEndDate as the
// strings Woo's sale_price/date_on_sale_to fields expect -- both empty
// when there's no active sale, which is the shape every caller building a
// WooProduct needs (push, sync-on-change).
func WooSaleFields(sku pmsDomain.SKU) (salePrice, saleEndDate string) {
	if sku.SalePriceMinorUnits == nil {
		return "", ""
	}
	salePrice = FormatMinorUnitsAsWooPrice(*sku.SalePriceMinorUnits)
	if sku.SaleEndDate != nil {
		saleEndDate = sku.SaleEndDate.Format(time.DateOnly)
	}
	return salePrice, saleEndDate
}

// wooImportedSaleFields is WooSaleFields' import-direction inverse. Gated
// on Woo's own OnSale flag, not just SalePrice being non-empty -- Woo can
// carry a sale_price configured for a future or already-expired window
// that OnSale correctly excludes, and this codebase has no "starts in the
// future" concept to represent that half-state (see WooProduct.OnSale's
// doc comment). Also guards the same invariant
// application/pms.ErrSalePriceExceedsPrice enforces (sale <= regular) --
// this codebase writes the SKU directly via the repository during import,
// never through CreateSKUUseCase, so that guard doesn't run on its own
// here; a sale price that would violate it is silently dropped (product
// still imports at its regular price) rather than failing the whole
// import over one malformed value.
func wooImportedSaleFields(wp integrationsDomain.WooProduct, priceMinorUnits int64) (*int64, *time.Time, error) {
	if !wp.OnSale || wp.SalePrice == "" {
		return nil, nil, nil
	}
	salePriceMinorUnits, err := ParseWooPriceToMinorUnits(wp.SalePrice)
	if err != nil {
		return nil, nil, err
	}
	if salePriceMinorUnits > priceMinorUnits {
		return nil, nil, nil
	}
	var saleEndDate *time.Time
	if wp.SaleEndDate != "" {
		if end, err := time.Parse(time.DateOnly, wp.SaleEndDate); err == nil {
			saleEndDate = &end
		}
	}
	return &salePriceMinorUnits, saleEndDate, nil
}

// wooVariantAttributeName is the single attribute CommerceOS declares on a
// Woo variable product when SyncVariantsAsWooVariations is on — every
// Variant becomes one option of this one attribute (e.g. "367g", "412g").
// CommerceOS doesn't model multiple independent attribute dimensions per
// product today, so one fixed attribute name is sufficient and avoids
// inventing schema the domain doesn't have.
const wooVariantAttributeName = "Variant"

// wooVariationToFields is wooProductToFields' counterpart for a single Woo
// variation — no name/description/status of its own (inherited from the
// parent), so the diffable surface is just price/stock/physical fields.
func wooVariationToFields(v integrationsDomain.WooVariation) map[string]string {
	fields := map[string]string{
		"regular_price":   v.RegularPrice,
		"sale_price":      v.SalePrice,
		"sale_end_date":   v.SaleEndDate,
		"weight":          v.Weight,
		"length":          v.Dimensions.Length,
		"width":           v.Dimensions.Width,
		"height":          v.Dimensions.Height,
		"attribute_value": v.AttributeValue,
	}
	addStockField(fields, v.ManageStock, v.StockQuantity)
	return fields
}
