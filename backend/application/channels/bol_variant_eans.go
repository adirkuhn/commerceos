package channels

import (
	"context"

	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

// bolVariantEAN is one sellable variant of a product with the EAN a push
// sends for it ("" when its SKU has none Bol accepts).
type bolVariantEAN struct {
	VariantID *string // nil for a product without variants (its listing's key)
	SKUCode   string
	EAN       string
}

// bolEANReader works out, as a push does, which variants of a product go
// to Bol and under which EAN (barcode, or the Bol override).
type bolEANReader struct {
	productRepo      pmsDomain.ProductRepository
	variantRepo      pmsDomain.VariantRepository
	skuRepo          pmsDomain.SKURepository
	overrideRepo     channelsDomain.BolProductOverrideRepository
	variantOverrides channelsDomain.BolVariantOverrideRepository
}

// read must run inside tenant.WithTenant. Bulk pools and variants without
// exactly one SKU are left out, as a push leaves them out.
func (r bolEANReader) read(ctx context.Context, productID, connectionID string) (*pmsDomain.Product, []bolVariantEAN, error) {
	product, err := r.productRepo.FindByID(ctx, productID)
	if err != nil {
		return nil, nil, err
	}
	variants, err := r.variantRepo.ListByProduct(ctx, productID)
	if err != nil {
		return nil, nil, err
	}
	override, err := r.overrideRepo.FindByProductAndConnection(ctx, productID, connectionID)
	if err != nil {
		return nil, nil, err
	}
	variantOverrides := map[string]*channelsDomain.BolVariantOverride{}
	if product.HasVariants {
		vos, err := r.variantOverrides.ListByProductAndConnection(ctx, productID, connectionID)
		if err != nil {
			return nil, nil, err
		}
		for i := range vos {
			variantOverrides[vos[i].VariantID] = &vos[i]
		}
	}
	var out []bolVariantEAN
	for _, v := range variants {
		skus, err := r.skuRepo.ListByVariant(ctx, v.ID)
		if err != nil {
			return nil, nil, err
		}
		if len(skus) != 1 || skus[0].UnitType == pmsDomain.SKUUnitTypeKilo {
			continue
		}
		vo := channelsDomain.BolOverrideForVariant(override, variantOverrides[v.ID], product.HasVariants)
		ean, _ := bolEAN(skus[0], vo)
		out = append(out, bolVariantEAN{VariantID: bolListingVariantID(*product, v.ID), SKUCode: skus[0].SKUCode, EAN: ean})
	}
	return product, out, nil
}
