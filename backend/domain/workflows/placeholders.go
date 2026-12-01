package workflows

import (
	"regexp"
	"strings"
)

// Placeholder is a value a workflow's text can name in braces, e.g.
// {amount}; it is filled in for each document.
type Placeholder string

const (
	// PAmount is the invoice's total.
	PAmount Placeholder = "amount"
	// PUnpaid is what is still to be paid.
	PUnpaid Placeholder = "unpaid"
	// PDueDate is when it is due.
	PDueDate Placeholder = "due_date"
	// PInvoiceDate is the invoice's date.
	PInvoiceDate Placeholder = "invoice_date"
	// PInvoiceNumber is the invoice's number.
	PInvoiceNumber Placeholder = "invoice_number"
	// PPaymentReference is what to mention when paying.
	PPaymentReference Placeholder = "payment_reference"
	// PIBAN is the shop's bank account.
	PIBAN Placeholder = "iban"
	// PAccountHolder is the name the bank account is in.
	PAccountHolder Placeholder = "account_holder"
	// PCompany is the shop's name.
	PCompany Placeholder = "company"
	// PCustomer is who the invoice is for.
	PCustomer Placeholder = "customer"
)

// Placeholders are all the values a text can name, in the order offered.
var Placeholders = []Placeholder{PAmount, PUnpaid, PDueDate, PInvoiceDate, PInvoiceNumber, PPaymentReference,
	PIBAN, PAccountHolder, PCompany, PCustomer}

var placeholderPattern = regexp.MustCompile(`\{([a-z_]+)\}`)

func known(name string) bool {
	for _, p := range Placeholders {
		if string(p) == name {
			return true
		}
	}
	return false
}

// Unknown is the names in braces in text that are no placeholder, each
// once, in order.
func Unknown(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range placeholderPattern.FindAllStringSubmatch(text, -1) {
		if name := m[1]; !known(name) && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// Fill puts the values in text's placeholders. A placeholder without a
// value, or an unknown name, stays as typed.
func Fill(text string, values map[Placeholder]string) string {
	return placeholderPattern.ReplaceAllStringFunc(text, func(tag string) string {
		if v, ok := values[Placeholder(strings.Trim(tag, "{}"))]; ok {
			return v
		}
		return tag
	})
}
