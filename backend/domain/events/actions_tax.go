package events

// Tax actions (backend/application/tax): links from a sales channel's own
// tax classes to the shop's sales VAT codes.
var (
	ExternalTaxClassLinkSet = defineAction("tax.external_tax_class_link.set",
		"A sales channel's tax class (e.g. a WooCommerce slug) was linked to a sales VAT code. data: provider, external_slug, vat_code_id.")
	ExternalTaxClassLinkDeleted = defineAction("tax.external_tax_class_link.deleted",
		"A channel tax class link was removed. data: provider, external_slug, vat_code_id.")
)
