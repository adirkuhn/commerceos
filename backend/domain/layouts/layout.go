// Package layouts is how a shop's documents look on paper: a style, an
// accent colour, a font, where the logo and the customer's address go, and
// a footer. A shop keeps named layouts per type of document (quotes,
// sales orders, invoices), one of each type its default; a document prints
// in the layout picked for it, else its type's default, else the standard
// layout.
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
	maxFooterLength = 500
	maxNameLength   = 80
)

var (
	ErrNotFound      = errs.New("LAYOUT_NOT_FOUND", "layout not found")
	ErrInvalidStyle  = errs.New("LAYOUT_INVALID_STYLE", "unknown layout style")
	ErrInvalidColor  = errs.New("LAYOUT_INVALID_COLOR", "the accent colour must look like #1a2b3c")
	ErrInvalidFont   = errs.New("LAYOUT_INVALID_FONT", "unknown font")
	ErrInvalidSide   = errs.New("LAYOUT_INVALID_SIDE", "a side is left or right")
	ErrFooterTooLong = errs.New("LAYOUT_FOOTER_TOO_LONG", "the footer can be at most 500 characters")
	ErrInvalidLogo   = errs.New("LAYOUT_INVALID_LOGO", "a logo is a PNG or JPEG image")
	ErrLogoTooLarge  = errs.New("LAYOUT_LOGO_TOO_LARGE", "a logo can be at most 512 KB")
	ErrInvalidKind   = errs.New("LAYOUT_INVALID_KIND", "a layout is for quotes, orders or invoices")
	ErrNameRequired  = errs.New("LAYOUT_NAME_REQUIRED", "give the layout a name")
	ErrNameTooLong   = errs.New("LAYOUT_NAME_TOO_LONG", "a layout's name can be at most 80 characters")
	ErrNameTaken     = errs.New("LAYOUT_NAME_TAKEN", "another layout for this type already has this name")
	ErrWrongKind     = errs.New("LAYOUT_WRONG_KIND", "this layout is for another type of document")
	ErrDefaultInUse  = errs.New("LAYOUT_DEFAULT_IN_USE", "the default layout cannot be deleted while the type has others; make another one the default first")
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
	ID       string
	TenantID string
	// Kind is the type of document it is for.
	Kind Kind
	Name string
	// IsDefault: documents of its kind that pick no layout print in it.
	IsDefault   bool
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
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Input is a layout's editable content.
type Input struct {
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

// New is a layout named name for documents of kind k.
func New(tenantID string, k Kind, name string, in Input, now time.Time) (*Layout, error) {
	if err := k.Check(); err != nil {
		return nil, err
	}
	l := &Layout{TenantID: tenantID, Kind: k, CreatedAt: now}
	if err := l.Rename(name, now); err != nil {
		return nil, err
	}
	if err := l.Revise(in, now); err != nil {
		return nil, err
	}
	return l, nil
}

// Rename names the layout; a refused name changes nothing.
func (l *Layout) Rename(name string, now time.Time) error {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return ErrNameRequired
	case utf8.RuneCountInString(name) > maxNameLength:
		return ErrNameTooLong
	}
	l.Name, l.UpdatedAt = name, now
	return nil
}

// Revise replaces the layout's content; refused content changes nothing.
func (l *Layout) Revise(in Input, now time.Time) error {
	footer := strings.TrimSpace(in.Footer)
	switch {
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
	l.Style, l.AccentColor, l.Font = in.Style, strings.ToLower(in.AccentColor), in.Font
	l.LogoSize, l.TextSize, l.HiddenDetails, l.HiddenFacts, l.HidePaymentText = logoSize, textSize, details, facts, in.HidePaymentText
	l.ShowPaymentQR = in.ShowPaymentQR
	l.LogoSide, l.AddressSide, l.Footer, l.Logo = in.LogoSide, in.AddressSide, footer, in.Logo
	l.UpdatedAt = now
	return nil
}

func validSide(s Side) bool { return s == Left || s == Right }

// Presets are the styles a shop starts a layout from, one per style. The
// first is the standard layout.
func Presets() []Input {
	return []Input{
		{Style: StyleClassic, AccentColor: "#1f2937", Font: FontSerif, LogoSide: Right, AddressSide: Left},
		{Style: StyleModern, AccentColor: "#0f766e", Font: FontSans, LogoSide: Left, AddressSide: Left},
		{Style: StyleCompact, AccentColor: "#4b5563", Font: FontSans, LogoSide: Right, AddressSide: Left},
	}
}

// Kind is a type of document a layout is for. A credit note prints as an
// invoice.
type Kind string

const (
	KindQuote   Kind = "quote"
	KindOrder   Kind = "order"
	KindInvoice Kind = "invoice"
)

// Kinds are every kind, in the order they are shown.
var Kinds = []Kind{KindQuote, KindOrder, KindInvoice}

// Check refuses a kind that is not a quote, order or invoice.
func (k Kind) Check() error {
	switch k {
	case KindQuote, KindOrder, KindInvoice:
		return nil
	}
	return ErrInvalidKind
}

// Standard is the layout of a type the shop has not laid out: the first
// preset.
func Standard(k Kind) Layout {
	p := Presets()[0]
	return Layout{Kind: k, Style: p.Style, AccentColor: p.AccentColor, Font: p.Font, LogoSide: p.LogoSide, AddressSide: p.AddressSide,
		LogoSize: LogoMedium, TextSize: TextNormal}
}

// For is the layout documents of kind k that pick none print in: the
// kind's default, else the standard one.
func For(all []Layout, k Kind) Layout {
	for _, l := range all {
		if l.Kind == k && l.IsDefault {
			return l
		}
	}
	return Standard(k)
}

// Choose is the layout a document of kind k prints in: the one it picked
// (chosen) while that is still one of the kind's, else For.
func Choose(all []Layout, chosen *string, k Kind) Layout {
	if chosen != nil {
		for _, l := range all {
			if l.ID == *chosen && l.Kind == k {
				return l
			}
		}
	}
	return For(all, k)
}

// CanDelete refuses to delete a kind's default while the kind has other
// layouts: one of them is made the default first. The last layout of a
// kind may go; its documents print in the standard layout again.
func CanDelete(all []Layout, l Layout) error {
	if !l.IsDefault {
		return nil
	}
	for _, o := range all {
		if o.Kind == l.Kind && o.ID != l.ID {
			return ErrDefaultInUse
		}
	}
	return nil
}

// Repository stores a shop's layouts. List is by kind (in the order of
// Kinds), then name; Create assigns ID. MakeDefault makes the layout its
// kind's only default.
type Repository interface {
	List(ctx context.Context) ([]Layout, error)
	Get(ctx context.Context, id string) (*Layout, error)
	Create(ctx context.Context, l *Layout) error
	Update(ctx context.Context, l *Layout) error
	Delete(ctx context.Context, id string) error
	MakeDefault(ctx context.Context, id string) error
}
