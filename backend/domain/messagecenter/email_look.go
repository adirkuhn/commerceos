package messagecenter

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// DefaultBrandColor is the built-in emails' header and button colour when
// the shop chose none (#387): the same dark grey as before.
const DefaultBrandColor = "#1f2937"

// Text colours on the main colour: whichever reads better (TextColorOn).
const (
	lightText = "#ffffff"
	darkText  = "#111111"
)

var (
	ErrBrandColorInvalid   = errs.New("EMAIL_LOOK_COLOR_INVALID", "the colour must be written as #rrggbb")
	ErrLogoTypeUnsupported = errs.New("EMAIL_LOOK_LOGO_TYPE_UNSUPPORTED", "the logo must be a PNG or JPG image")
	ErrLogoTooLarge        = errs.New("EMAIL_LOOK_LOGO_TOO_LARGE", "the logo can be at most 1 MB")
	brandColorPattern      = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// EmailLook is a shop's own look in the built-in customer emails (#387):
// one main colour for the header and the buttons, and a logo next to its
// name. Empty fields: not set, the emails look as before.
type EmailLook struct {
	TenantID string
	// Color is #rrggbb (lower case), "" when not set.
	Color string
	// LogoURL is the public address CommerceOS gave the uploaded logo --
	// never one a client sent -- "" for none.
	LogoURL string
}

// ValidBrandColor reports whether c is a colour the emails can use: #rrggbb
// and nothing else, so it is safe inside a style attribute.
func ValidBrandColor(c string) bool { return brandColorPattern.MatchString(c) }

// NormalizeBrandColor is c in lower case; "" stays "" (not set).
func NormalizeBrandColor(c string) (string, error) {
	if c == "" {
		return "", nil
	}
	if !ValidBrandColor(c) {
		return "", ErrBrandColorInvalid
	}
	return strings.ToLower(c), nil
}

// Variables are what the built-in templates' layout reads: brand_color,
// brand_text_color (white or dark by contrast) and store_logo_url. Nothing
// set gives exactly the look the emails had before.
func (l EmailLook) Variables() map[string]any {
	color := DefaultBrandColor
	if ValidBrandColor(l.Color) {
		color = strings.ToLower(l.Color)
	}
	return map[string]any{"brand_color": color, "brand_text_color": TextColorOn(color), "store_logo_url": l.LogoURL}
}

// TextColorOn is the text colour that reads best on background (#rrggbb):
// white or dark, whichever contrasts more (WCAG relative luminance).
func TextColorOn(background string) string {
	l := luminance(background)
	onWhite := (1.05) / (l + 0.05)
	onDark := (l + 0.05) / (luminance(darkText) + 0.05)
	if onWhite >= onDark {
		return lightText
	}
	return darkText
}

func luminance(hex string) float64 {
	if !ValidBrandColor(hex) {
		return 0
	}
	channel := func(i int) float64 {
		v, _ := strconv.ParseUint(hex[i:i+2], 16, 8)
		c := float64(v) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(1) + 0.7152*channel(3) + 0.0722*channel(5)
}

// EmailLookRepository keeps a shop's EmailLook.
type EmailLookRepository interface {
	// Get is the shop's look; empty when it never saved one.
	Get(ctx context.Context) (EmailLook, error)
	Save(ctx context.Context, l EmailLook) error
}
