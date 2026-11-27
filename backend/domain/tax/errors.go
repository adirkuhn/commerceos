package tax

import (
	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrExternalTaxClassLinkNotFound = errs.New("EXTERNAL_TAX_CLASS_LINK_NOT_FOUND", "external tax class link not found")
	// ErrProviderRequired guards Provider only -- ExternalSlug legitimately
	// can be "" (e.g. WooCommerce's own Standard rate has an empty
	// tax_class slug), so it has no required-non-empty check.
	ErrProviderRequired = errs.New("TAX_PROVIDER_REQUIRED", "provider is required")
	// ErrUnknownVATCode: a link must point at one of the shop's sales VAT codes.
	ErrUnknownVATCode = errs.New("TAX_UNKNOWN_VAT_CODE", "pick one of the shop's sales VAT codes")
)
