package pms

import "context"

// SKUDisplay is what a screen shows for a SKU it only refers to: its code,
// its product's name and the image its variant picks. Packing uses it for
// the SKU a substitute or extra item puts in the box, which no order line
// names yet.
type SKUDisplay struct {
	SKUID       string
	SKUCode     string
	ProductID   string
	ProductName string
	// FeaturedMediaID is the variant's chosen image -- nil shows the
	// product's first image.
	FeaturedMediaID *string
}

// SKUDisplayLister loads the display facts of many SKUs in one query. An
// unknown or deleted SKU is left out, not an error.
type SKUDisplayLister interface {
	ListDisplayByIDs(ctx context.Context, skuIDs []string) ([]SKUDisplay, error)
}
