package tax

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/vat"
)

// TaxRateResolver answers "which VAT rate is this product sold at" for
// other modules: its own VAT code, else the shop's default sales code. It
// reads inside the caller's transaction (tenant.WithTenant), so it opens
// none of its own.
type TaxRateResolver struct {
	codes vat.Repository
}

func NewTaxRateResolver(codes vat.Repository) *TaxRateResolver {
	return &TaxRateResolver{codes: codes}
}

// RateBasisPoints is the rate of vatCodeID (nil = the default code); 0
// when the shop has none, the same "unset is zero" reading as checkout's
// tax.
func (r *TaxRateResolver) RateBasisPoints(ctx context.Context, vatCodeID *string) (int64, error) {
	bp, _, err := r.Rate(ctx, vatCodeID)
	return bp, err
}

// Rate is RateBasisPoints plus whether a rate is found at all: false when
// the code is unknown or, for a nil vatCodeID, the shop has no default --
// a 0% code is a found rate.
func (r *TaxRateResolver) Rate(ctx context.Context, vatCodeID *string) (int64, bool, error) {
	codes, err := r.codes.List(ctx)
	if err != nil {
		return 0, false, fmt.Errorf("taxRateResolver: %w", err)
	}
	bp, ok := vat.RateOf(codes, vatCodeID)
	return int64(bp), ok, nil
}
