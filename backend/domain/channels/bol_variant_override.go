package channels

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	// ErrBolDuplicateEAN: two variants of one product would go to Bol under
	// the same EAN, so Bol would see them as one offer.
	ErrBolDuplicateEAN = errs.New("BOL_DUPLICATE_EAN", "another variant of this product already goes to Bol under this EAN")
	// ErrBolVariantsFailed: a product with variants was pushed, but some of
	// its variants could not be; the ones that could were pushed anyway.
	ErrBolVariantsFailed = errs.NewWithCause("BOL_VARIANTS_FAILED", "some variants could not be pushed to Bol")
	// ErrBolReferenceTooLong: Bol's offer reference holds at most 100
	// characters.
	ErrBolReferenceTooLong = errs.New("BOL_REFERENCE_TOO_LONG", "the Bol reference can be at most 100 characters")
	// ErrBolInvalidCustomPrice: a variant's own Bol price must be positive.
	ErrBolInvalidCustomPrice = errs.New("BOL_INVALID_CUSTOM_PRICE", "the Bol price must be more than zero")
)

const maxBolReference = 100

// BolVariantOverride is what one variant of a product sends to one Bol
// connection differently from the product's own Bol settings
// (BolProductOverride): its EAN, title, price and offer reference. A
// variant without a row, or with a field left empty, follows the product.
type BolVariantOverride struct {
	ID                    string
	TenantID              string
	VariantID             string
	ConnectionID          string
	EANOverride           *string
	NameOverride          *string
	CustomPriceMinorUnits *int64
	ReferenceOverride     *string
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// Normalized trims the text fields and turns blank ones into nil.
func (v BolVariantOverride) Normalized() BolVariantOverride {
	v.EANOverride = blankToNil(v.EANOverride)
	v.NameOverride = blankToNil(v.NameOverride)
	v.ReferenceOverride = blankToNil(v.ReferenceOverride)
	return v
}

// Empty reports an override that changes nothing, so no row is kept.
func (v BolVariantOverride) Empty() bool {
	return v.EANOverride == nil && v.NameOverride == nil && v.CustomPriceMinorUnits == nil && v.ReferenceOverride == nil
}

// Validate checks a normalized override. The EAN itself is checked when
// the variant is pushed, like the product-level EAN override.
func (v BolVariantOverride) Validate() error {
	if v.ReferenceOverride != nil && len([]rune(*v.ReferenceOverride)) > maxBolReference {
		return ErrBolReferenceTooLong
	}
	if v.CustomPriceMinorUnits != nil && *v.CustomPriceMinorUnits <= 0 {
		return ErrBolInvalidCustomPrice
	}
	return nil
}

// BolOverrideForVariant is the Bol settings one variant is pushed with:
// the product's, with the variant's own values on top. For a product with
// several variants the product-level EAN override never applies — it
// would send every variant under the same EAN — so each variant goes
// under its own override or its own barcode. product and variant may be
// nil; the result is nil only when both are.
func BolOverrideForVariant(product *BolProductOverride, variant *BolVariantOverride, severalVariants bool) *BolProductOverride {
	if product == nil && variant == nil {
		return nil
	}
	var o BolProductOverride
	if product != nil {
		o = *product
	}
	if severalVariants {
		o.EANOverride = nil
	}
	if variant != nil {
		if variant.EANOverride != nil {
			o.EANOverride = variant.EANOverride
		}
		if variant.NameOverride != nil {
			o.NameOverride = variant.NameOverride
		}
		if variant.CustomPriceMinorUnits != nil {
			o.CustomPriceMinorUnits = variant.CustomPriceMinorUnits
		}
		if variant.ReferenceOverride != nil {
			o.ReferenceOverride = variant.ReferenceOverride
		}
	}
	return &o
}

func blankToNil(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

type BolVariantOverrideRepository interface {
	// ListByProductAndConnection is every variant override of the
	// product's variants for the connection.
	ListByProductAndConnection(ctx context.Context, productID, connectionID string) ([]BolVariantOverride, error)
	// Save inserts or updates the (variant, connection) row; Delete
	// removes it (no error when there is none).
	Save(ctx context.Context, o *BolVariantOverride) error
	Delete(ctx context.Context, variantID, connectionID string) error
}
