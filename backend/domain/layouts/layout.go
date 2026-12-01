// Package layouts is how a shop's documents (invoices, credit notes,
// quotes) look on paper: a style, an accent colour, a font, where the logo
// and the customer's address go, and a footer. A shop keeps a few and
// marks one as its default; each document may pick its own.
package layouts

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

const (
	MaxLogoBytes    = 512 << 10
	maxNameLength   = 80
	maxFooterLength = 500
)

var (
	ErrNotFound      = errs.New("LAYOUT_NOT_FOUND", "layout not found")
	ErrNameRequired  = errs.New("LAYOUT_NAME_REQUIRED", "a layout needs a name")
	ErrNameTooLong   = errs.New("LAYOUT_NAME_TOO_LONG", "a layout's name can be at most 80 characters")
	ErrInvalidStyle  = errs.New("LAYOUT_INVALID_STYLE", "unknown layout style")
	ErrInvalidColor  = errs.New("LAYOUT_INVALID_COLOR", "the accent colour must look like #1a2b3c")
	ErrInvalidFont   = errs.New("LAYOUT_INVALID_FONT", "unknown font")
	ErrInvalidSide   = errs.New("LAYOUT_INVALID_SIDE", "a side is left or right")
	ErrFooterTooLong = errs.New("LAYOUT_FOOTER_TOO_LONG", "the footer can be at most 500 characters")
	ErrInvalidLogo   = errs.New("LAYOUT_INVALID_LOGO", "a logo is a PNG or JPEG image")
	ErrLogoTooLarge  = errs.New("LAYOUT_LOGO_TOO_LARGE", "a logo can be at most 512 KB")
	ErrLastLayout    = errs.New("LAYOUT_DEFAULT_IN_USE", "a default layout cannot be deleted; make another one the default for its documents first")
	ErrInvalidKind   = errs.New("LAYOUT_INVALID_KIND", "a layout is the default for quotes, orders or invoices")
)

// Style is the page's arrangement.
type Style string

const (
	// StyleClassic: dark headings and rules; the accent tints the total.
	StyleClassic Style = "classic"
	// StyleModern: a strip, the title, headings and rules in the accent colour.
	StyleModern Style = "modern"
	// StyleCompact: smaller type and tighter lines, for long documents.
	StyleCompact Style = "compact"
)

type Font string

const (
	FontSans  Font = "sans"
	FontSerif Font = "serif"
)

type Side string

const (
	Left  Side = "left"
	Right Side = "right"
	// Center is for the logo only.
	Center Side = "center"
)

// Logo is a PNG or JPEG shown at the top of the page.
type Logo struct {
	ContentType string
	Data        []byte
}

type Layout struct {
	ID          string
	TenantID    string
	Name        string
	Style       Style
	AccentColor string
	Font        Font
	LogoSide    Side
	// AddressSide is where the customer's address goes: left fits a
	// window envelope in the Netherlands.
	AddressSide Side
	Footer      string
	Logo        *Logo
	LogoSize    LogoSize
	TextSize    TextSize
	// HiddenDetails are the shop's details left off the page;
	// HiddenFacts the facts left out of the row under the title. Empty
	// prints them all.
	HiddenDetails []SenderDetail
	HiddenFacts   []Fact
	// HidePaymentText leaves out how to pay at the end of an invoice.
	HidePaymentText bool
	// ShowPaymentQR prints a SEPA payment QR code on invoices that can be
	// paid by bank transfer.
	ShowPaymentQR bool
	// Defaults are the document types this layout is the default for.
	Defaults  []Kind
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Input is a layout's editable content.
type Input struct {
	Name        string
	Style       Style
	AccentColor string
	Font        Font
	LogoSide    Side
	AddressSide Side
	Footer      string
	// Logo nil means none.
	Logo *Logo
	// LogoSize and TextSize empty take medium and normal.
	LogoSize        LogoSize
	TextSize        TextSize
	HiddenDetails   []SenderDetail
	HiddenFacts     []Fact
	HidePaymentText bool
	ShowPaymentQR   bool
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func New(tenantID string, in Input, now time.Time) (*Layout, error) {
	l := &Layout{TenantID: tenantID, CreatedAt: now}
	if err := l.Revise(in, now); err != nil {
		return nil, err
	}
	return l, nil
}

// Revise replaces the layout's content; refused content changes nothing.
func (l *Layout) Revise(in Input, now time.Time) error {
	name, footer := strings.TrimSpace(in.Name), strings.TrimSpace(in.Footer)
	switch {
	case name == "":
		return ErrNameRequired
	case utf8.RuneCountInString(name) > maxNameLength:
		return ErrNameTooLong
	case in.Style != StyleClassic && in.Style != StyleModern && in.Style != StyleCompact:
		return ErrInvalidStyle
	case !hexColor.MatchString(in.AccentColor):
		return ErrInvalidColor
	case in.Font != FontSans && in.Font != FontSerif:
		return ErrInvalidFont
	case !validSide(in.LogoSide) && in.LogoSide != Center, !validSide(in.AddressSide):
		return ErrInvalidSide
	case utf8.RuneCountInString(footer) > maxFooterLength:
		return ErrFooterTooLong
	}
	if in.Logo != nil {
		if (in.Logo.ContentType != "image/png" && in.Logo.ContentType != "image/jpeg") || len(in.Logo.Data) == 0 {
			return ErrInvalidLogo
		}
		if len(in.Logo.Data) > MaxLogoBytes {
			return ErrLogoTooLarge
		}
	}
	logoSize, textSize, details, facts, err := options(in)
	if err != nil {
		return err
	}
	l.Name, l.Style, l.AccentColor, l.Font = name, in.Style, strings.ToLower(in.AccentColor), in.Font
	l.LogoSize, l.TextSize, l.HiddenDetails, l.HiddenFacts, l.HidePaymentText = logoSize, textSize, details, facts, in.HidePaymentText
	l.ShowPaymentQR = in.ShowPaymentQR
	l.LogoSide, l.AddressSide, l.Footer, l.Logo = in.LogoSide, in.AddressSide, footer, in.Logo
	l.UpdatedAt = now
	return nil
}

func validSide(s Side) bool { return s == Left || s == Right }

// Presets are the layouts a shop starts from, one per style. The first is
// what documents use while a shop has none of its own.
func Presets() []Input {
	return []Input{
		{Name: "Classic", Style: StyleClassic, AccentColor: "#1f2937", Font: FontSerif, LogoSide: Right, AddressSide: Left},
		{Name: "Modern", Style: StyleModern, AccentColor: "#0f766e", Font: FontSans, LogoSide: Left, AddressSide: Left},
		{Name: "Compact", Style: StyleCompact, AccentColor: "#4b5563", Font: FontSans, LogoSide: Right, AddressSide: Left},
	}
}

// Kind is a type of document a layout can be the default for. A credit
// note prints as an invoice.
type Kind string

const (
	KindQuote   Kind = "quote"
	KindOrder   Kind = "order"
	KindInvoice Kind = "invoice"
)

// Kinds are every kind, in the order they are shown.
var Kinds = []Kind{KindQuote, KindOrder, KindInvoice}

// IsDefaultFor reports whether the layout is the default for k.
func (l Layout) IsDefaultFor(k Kind) bool {
	for _, d := range l.Defaults {
		if d == k {
			return true
		}
	}
	return false
}

// CheckKinds checks a set of kinds and returns it without repeats, in the
// order of Kinds.
func CheckKinds(in []Kind) ([]Kind, error) {
	seen := map[Kind]bool{}
	for _, k := range in {
		if k != KindQuote && k != KindOrder && k != KindInvoice {
			return nil, ErrInvalidKind
		}
		seen[k] = true
	}
	out := []Kind{}
	for _, k := range Kinds {
		if seen[k] {
			out = append(out, k)
		}
	}
	return out, nil
}

// Resolve is the layout a document of kind k is printed with: its own
// when it still exists, else the default for its kind, else the shop's
// first layout, else the first preset.
func Resolve(all []Layout, chosen *string, k Kind) Layout {
	if chosen != nil {
		for _, l := range all {
			if l.ID == *chosen {
				return l
			}
		}
	}
	for _, l := range all {
		if l.IsDefaultFor(k) {
			return l
		}
	}
	if len(all) > 0 {
		return all[0]
	}
	p := Presets()[0]
	return Layout{Name: p.Name, Style: p.Style, AccentColor: p.AccentColor, Font: p.Font, LogoSide: p.LogoSide, AddressSide: p.AddressSide,
		LogoSize: LogoMedium, TextSize: TextNormal}
}

// Repository stores a shop's layouts; Create assigns ID. List is by name.
// SetDefaults makes a layout the default for exactly kinds: those kinds
// move to it from any other layout, and kinds it held but is not given
// are left without a default.
type Repository interface {
	List(ctx context.Context) ([]Layout, error)
	Get(ctx context.Context, id string) (*Layout, error)
	Create(ctx context.Context, l *Layout) error
	Update(ctx context.Context, l *Layout) error
	Delete(ctx context.Context, id string) error
	SetDefaults(ctx context.Context, id string, kinds []Kind) error
}
