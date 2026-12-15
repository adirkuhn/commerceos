package suppliers

import "context"

func fillText(dst *string, v string) {
	if *dst == "" {
		*dst = v
	}
}

// MergedWith is s as it stays when o, the same supplier stored twice, is
// merged into it: s's fields are kept, those s has empty are taken from
// o. The address (with its country) is taken only as a whole, when s has
// none; the IBAN only with its BIC.
func (s Supplier) MergedWith(o Supplier) Supplier {
	fillText(&s.Name, o.Name)
	fillText(&s.Email, o.Email)
	fillText(&s.Phone, o.Phone)
	d := &s.Details
	if d.Address1 == "" {
		if o.Details.Address1 != "" {
			d.Address1, d.Address2, d.Postcode, d.City = o.Details.Address1, o.Details.Address2, o.Details.Postcode, o.Details.City
		}
		fillText(&s.Country, o.Country)
	}
	fillText(&d.VATNumber, o.Details.VATNumber)
	fillText(&d.KVKNumber, o.Details.KVKNumber)
	if d.IBAN == "" && o.Details.IBAN != "" {
		d.IBAN, d.BIC = o.Details.IBAN, o.Details.BIC
	}
	if s.LeadTimeDays == nil {
		s.LeadTimeDays = o.LeadTimeDays
	}
	if s.PaymentTermDays == nil {
		s.PaymentTermDays = o.PaymentTermDays
	}
	if s.DefaultLedgerAccountID == nil {
		s.DefaultLedgerAccountID = o.DefaultLedgerAccountID
	}
	fillText(&s.Notes, o.Notes)
	return s
}

// Merger folds one supplier into another. It runs in the caller's tenant
// transaction.
type Merger interface {
	// Merge saves keep (MergedWith the other already) and moves
	// everything of dropID onto it: its purchase orders, incoming
	// documents, cost entries, product aliases and what was learnt from
	// its documents (where keep has none of its own), custom field
	// values, import links and source ids; then deletes dropID.
	Merge(ctx context.Context, keep *Supplier, dropID string) error
}
