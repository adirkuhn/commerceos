package tax

import "time"

// ExternalTaxClassLink maps one external channel's own tax-class identifier
// (e.g. WooCommerce's tax_class slug -- "" means its Standard rate) to one
// of the shop's sales VAT codes (domain/vat). Import creates one the first
// time it sees a new slug; staff can point it at another code later.
type ExternalTaxClassLink struct {
	ID       string
	TenantID string
	// Provider identifies the source channel -- "woocommerce" today, kept
	// as its own field (not hardcoded) so a future channel's own tax
	// classes can share this same table.
	Provider     string
	ExternalSlug string
	VATCodeID    string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}
