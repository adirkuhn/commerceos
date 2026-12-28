package customers

import "context"

func fillText(dst *string, v string) {
	if *dst == "" {
		*dst = v
	}
}

// MergedWith is c as it stays when o, the same customer stored twice, is
// merged into it: c's fields are kept, those c has empty are taken from
// o. The billing address is taken only as a whole, when c has none, so
// two addresses are never mixed; the shipping copy follows c's own
// addresses (o's join them, not as the default).
func (c Customer) MergedWith(o Customer) Customer {
	if c.WooCustomerID == nil {
		c.WooCustomerID = o.WooCustomerID
	}
	if c.CompanyName == "" && o.CompanyName != "" {
		c.CompanyName = o.CompanyName
		if c.Type == "" || c.Type == TypePrivate {
			c.Type = o.Type
		}
	}
	fillText(&c.ClientNumber, o.ClientNumber)
	fillText(&c.KVKNumber, o.KVKNumber)
	fillText(&c.VATNumber, o.VATNumber)
	fillText(&c.Email, o.Email)
	fillText(&c.FirstName, o.FirstName)
	fillText(&c.LastName, o.LastName)
	if c.PhoneE164 == "" && o.PhoneE164 != "" {
		// The number comes with whether it is confirmed and the choice
		// made with it (#344).
		c.PhoneE164, c.PhoneConfirmedAt = o.PhoneE164, o.PhoneConfirmedAt
	}
	if c.TrackingChannel == "" {
		c.TrackingChannel = o.TrackingChannel
	}
	fillText(&c.Username, o.Username)
	fillText(&c.Role, o.Role)
	fillText(&c.AvatarURL, o.AvatarURL)
	fillText(&c.CustomerNote, o.CustomerNote)
	b := &c.Billing
	if b.Address1 == "" && o.Billing.Address1 != "" {
		b.Address1, b.Address2, b.City, b.State, b.Postcode, b.Country =
			o.Billing.Address1, o.Billing.Address2, o.Billing.City, o.Billing.State, o.Billing.Postcode, o.Billing.Country
	}
	fillText(&b.FirstName, o.Billing.FirstName)
	fillText(&b.LastName, o.Billing.LastName)
	fillText(&b.Company, o.Billing.Company)
	fillText(&b.Email, o.Billing.Email)
	fillText(&b.Phone, o.Billing.Phone)
	i := &c.Invoicing
	fillText(&i.Attention, o.Invoicing.Attention)
	fillText(&i.ReminderEmail, o.Invoicing.ReminderEmail)
	fillText(&i.IBAN, o.Invoicing.IBAN)
	fillText(&i.Language, o.Invoicing.Language)
	if i.PaymentTermDays == nil {
		i.PaymentTermDays = o.Invoicing.PaymentTermDays
	}
	if i.WorkflowID == nil {
		i.WorkflowID = o.Invoicing.WorkflowID
	}
	return c
}

// Merger folds one customer into another. It runs in the caller's tenant
// transaction.
type Merger interface {
	// Merge saves keep (MergedWith the other already) and moves
	// everything of dropID onto it: its sales orders, quotes, invoices,
	// recurring invoices, contact persons, shipping addresses, WhatsApp
	// messages, custom field values, import links and source ids (a web
	// shop's customer id keep has one of already is kept as a source id);
	// then deletes dropID. Its storefront sessions end.
	Merge(ctx context.Context, keep *Customer, dropID string) error
}
