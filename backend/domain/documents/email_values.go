package documents

import "github.com/adirkuhn/commerceos/domain/workflows"

// emailPlaceholders are the Message Center variables (domain/messagecenter
// SelfSentTriggers) that are a workflow placeholder too.
var emailPlaceholders = map[string]workflows.Placeholder{
	"customer_name": workflows.PCustomer, "customer_first_name": workflows.PCustomerFirstName, "order_number": workflows.POrderNumber,
	"invoice_number": workflows.PInvoiceNumber, "invoice_date": workflows.PInvoiceDate, "due_date": workflows.PDueDate,
	"amount": workflows.PAmount, "unpaid": workflows.PUnpaid, "payment_reference": workflows.PPaymentReference,
	"iban": workflows.PIBAN, "account_holder": workflows.PAccountHolder,
}

// EmailValues are the document's values for its Message Center email
// (#409), written in its language: the order and the first name "" when
// it has none (the texts then name the invoice, greet without a name),
// the shop's name, email and phone as the document goes out (its sender
// identity). A credit note gives its own
// number, the invoice it credits and the amount credited.
func EmailValues(d Document) map[string]any {
	switch d.Kind {
	case KindQuote, KindOrder:
		return quoteOrderValues(d)
	}
	pay := PaymentValues(d)
	v := map[string]any{"customer_first_name": d.CustomerFirstName, "order_number": d.OrderNumber}
	withSender(v, d)
	for name, p := range emailPlaceholders {
		if _, set := v[name]; !set {
			v[name] = pay[p]
		}
	}
	if d.Kind == KindCreditNote {
		gross := d.Gross
		if gross < 0 {
			gross = -gross
		}
		v["credit_note_number"], v["credited_invoice_number"] = d.Number, d.CreditsNumber
		v["amount"] = Money(gross, d.Currency, d.Language)
	}
	return v
}

// quoteOrderValues are a quote's or an order confirmation's values: its
// number (an order's as the customer knows it), date and total, whom it
// is for and from.
func quoteOrderValues(d Document) map[string]any {
	v := map[string]any{"customer_name": d.Recipient.Name, "customer_first_name": d.CustomerFirstName,
		"amount": Money(d.Gross, d.Currency, d.Language)}
	if d.Kind == KindQuote {
		v["quote_number"], v["quote_date"], v["valid_until"] = d.Number, Date(d.Date), ""
		if d.ValidUntil != nil {
			v["valid_until"] = Date(d.ValidUntil)
		}
	} else {
		v["order_number"], v["order_date"] = d.Number, Date(d.Date)
		if d.OrderNumber != "" {
			v["order_number"] = d.OrderNumber
		}
	}
	withSender(v, d)
	return v
}

// withSender sets the shop's name, email and phone in v as the document
// goes out (its sender identity), where they are set.
func withSender(v map[string]any, d Document) {
	for name, value := range map[string]string{"store_name": d.Sender.Name, "store_email": d.Sender.Email, "store_phone": d.Sender.Phone} {
		if value != "" {
			v[name] = value
		}
	}
}

// EmailPlaceholders is EmailValues with each value a workflow placeholder
// stands for written as that placeholder ("{unpaid}"): the text written
// from them keeps the placeholders, filled in when the email goes out
// (FillPaymentText), so an email planned for later says what is due then.
// An empty value stays empty, so the text still leaves it out. A credit
// note's values are its own, never placeholders.
func EmailPlaceholders(d Document) map[string]any {
	v := EmailValues(d)
	if d.Kind == KindCreditNote {
		return v
	}
	for name, p := range emailPlaceholders {
		if s, _ := v[name].(string); s != "" {
			v[name] = "{" + string(p) + "}"
		}
	}
	// The shop's name as the workflows name it: filled in as the email
	// goes out, so a text is the same with or without a name set yet.
	v["store_name"] = "{" + string(workflows.PCompany) + "}"
	return v
}
