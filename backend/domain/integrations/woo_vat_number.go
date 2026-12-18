package integrations

import (
	"github.com/adirkuhn/commerceos/domain/vatnumber"
	"slices"
	"strings"
	"unicode/utf8"
)

// DefaultWooVATNumberMetaKeys are the order meta keys the common
// WooCommerce VAT plugins store the buyer's VAT number under, read in this
// order. A connection uses them until it sets its own list.
//
//   - _billing_vat_number: WooCommerce EU VAT Number (2.3.21 and later)
//   - _vat_number: WooCommerce EU VAT Number (older versions)
//   - vat_number: Aelia EU VAT Assistant; also a custom field added by hand
//   - VAT Number: WooCommerce EU VAT Compliance
//   - _billing_eu_vat_number: EU VAT for WooCommerce (WPFactory)
//   - yweu_billing_vat: YITH WooCommerce EU VAT
//   - billing_vat: German Market
//   - _billing_vat_id: Germanized Pro
//   - _billing_dic: EU/UK VAT Manager for WooCommerce
//   - _billing_eu_vat: WooCommerce EU VAT & B2B
//   - _billing_btw_nummer: a Dutch-named custom checkout field
var DefaultWooVATNumberMetaKeys = []string{
	"_billing_vat_number",
	"_vat_number",
	"vat_number",
	"VAT Number",
	"_billing_eu_vat_number",
	"yweu_billing_vat",
	"billing_vat",
	"_billing_vat_id",
	"_billing_dic",
	"_billing_eu_vat",
	"_billing_btw_nummer",
}

// MaxWooVATNumberMetaKeys and MaxWooMetaKeyLength bound a connection's own
// list: a few keys is all a shop needs, and WordPress stores a meta key in
// at most 255 characters.
const (
	MaxWooVATNumberMetaKeys = 30
	MaxWooMetaKeyLength     = 255
)

// ValidateWooVATNumberMetaKeys checks a list as NormalizeWooVATNumberMetaKeys
// returns it.
func ValidateWooVATNumberMetaKeys(keys []string) error {
	if len(keys) > MaxWooVATNumberMetaKeys {
		return ErrInvalidWooVATNumberMetaKeys
	}
	for _, k := range keys {
		if utf8.RuneCountInString(k) > MaxWooMetaKeyLength {
			return ErrInvalidWooVATNumberMetaKeys
		}
	}
	return nil
}

// VATNumberMetaKeys is the order meta keys this connection reads the
// buyer's VAT number from: its own list, else the defaults.
func (c Connection) VATNumberMetaKeys() []string {
	if len(c.WooVATNumberMetaKeys) == 0 {
		return DefaultWooVATNumberMetaKeys
	}
	return c.WooVATNumberMetaKeys
}

// NormalizeWooVATNumberMetaKeys cleans a list of meta keys as typed: each
// trimmed, blanks and repeats dropped. nil means "use the defaults": an
// empty list, or one that is exactly the defaults, so a connection keeps
// following the defaults until it really sets its own.
func NormalizeWooVATNumberMetaKeys(keys []string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	if len(out) == 0 || slices.Equal(out, DefaultWooVATNumberMetaKeys) {
		return nil
	}
	return out
}

// WooVATNumber is the buyer's VAT number from a Woo order's meta: the
// value of the first key in keys (in that order) that has one, trimmed.
// "" when none has.
func WooVATNumber(meta []WooMetaData, keys []string) string {
	for _, key := range keys {
		for _, m := range meta {
			if m.Key != key {
				continue
			}
			if v := vatnumber.Key(m.Value); v != "" {
				return v
			}
		}
	}
	return ""
}
