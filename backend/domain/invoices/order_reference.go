package invoices

import (
	"regexp"
	"strings"
)

// orderRef is how a webshop's invoice names its order: "Order #1234" or
// "Order 1234" (any case).
var orderRef = regexp.MustCompile(`(?i)^order\s*#?\s*(\S+)$`)

// OrderKeyOf is the order number or id an invoice recorded from elsewhere
// names in its reference: the number of "Order #1234", else the reference
// as it is (a till's receipt id). A refund names the order it refunds, not
// one it invoices, so it names none.
func OrderKeyOf(reference string) (string, bool) {
	ref := strings.TrimSpace(reference)
	if ref == "" || strings.HasPrefix(strings.ToLower(ref), "refund") {
		return "", false
	}
	if m := orderRef.FindStringSubmatch(ref); m != nil {
		return m[1], true
	}
	return ref, true
}

// OrderReferences are the references an invoice recorded from elsewhere
// may carry for an order known by keys (its number, its id where it came
// from): each key as it is and as "Order #key" and "Order key". Blank and
// repeated keys are left out.
func OrderReferences(keys ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		for _, r := range []string{k, "Order #" + k, "Order " + k} {
			if !seen[r] {
				seen[r] = true
				out = append(out, r)
			}
		}
	}
	return out
}

// OrderKeyMatch is an order whose number or id where it came from is Key,
// and the invoice it has ("" for none).
type OrderKeyMatch struct {
	Key       string
	OrderID   string
	InvoiceID string
}
