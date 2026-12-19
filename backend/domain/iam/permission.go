package iam

import "strings"

// Rule format: {system}.{resource}.{action} — e.g. pms.products.create,
// contacts.customer_shipping_addresses.delete (see middleware.RouteAccess.Rules).
type Rule string

func (r Rule) Validate() error {
	parts := strings.Split(string(r), ".")
	if len(parts) != 3 {
		return ErrPermissionInvalid
	}
	for _, p := range parts {
		if strings.TrimSpace(p) == "" {
			return ErrPermissionInvalid
		}
	}
	return nil
}

func (r Rule) String() string { return string(r) }

// RuleInfo is one rule an owner can grant a group, with the writes it
// allows ("METHOD /path"; none for a rule a use case checks itself).
type RuleInfo struct {
	Rule   Rule
	Routes []string
}
