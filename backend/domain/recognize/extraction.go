// Package recognize reads incoming documents: from an e-invoice (UBL or
// Factur-X) or the text of a PDF, scan or photo it proposes the document's
// kind, supplier, dates, amounts, VAT and lines, each flagged certain or
// uncertain. It is pure: reading files and OCR happen outside it.
package recognize

import (
	"time"
)

// Source tells where an extraction came from.
type Source string

const (
	SourceEInvoice Source = "e_invoice" // UBL (Peppol) or Factur-X XML, exact
	SourceText     Source = "text"      // the text of a digital PDF
	SourceOCR      Source = "ocr"       // text read from a scan or photo
	SourceAI       Source = "ai"        // the optional AI model
)

// Kind is the document type an extraction suggests.
type Kind string

const (
	KindUnknown         Kind = ""
	KindPurchaseInvoice Kind = "purchase_invoice"
	KindReceipt         Kind = "receipt"
	// KindCreditNote is a supplier's credit note; its amounts are read as
	// printed, positive.
	KindCreditNote Kind = "credit_note"
)

// PricesFrom is what told whether prices include VAT.
type PricesFrom string

const (
	PricesFromTotals  PricesFrom = "totals"  // the lines make the total incl. or excl. VAT
	PricesFromHeader  PricesFrom = "header"  // the header of the lines says so
	PricesFromReceipt PricesFrom = "receipt" // a till receipt's prices usually do
)

// Confidence is how sure a value is; uncertain values are flagged for review.
type Confidence string

const (
	Certain   Confidence = "certain"
	Uncertain Confidence = "uncertain"
)

// Value is an extracted value with how sure it is. The zero value is not
// found.
type Value[T any] struct {
	V          T
	Found      bool
	Confidence Confidence
}

// Supplier is what identifies the sender, to match or create a contact.
type Supplier struct {
	Name      string
	VATNumber string // e.g. NL123456789B01, normalised without spaces
	KVK       string // 8 digits
	IBAN      string // normalised, without spaces
	Email     string
	Website   string
	Address1  string
	Zipcode   string
	City      string
	Country   string // ISO 3166-1 alpha-2
	Phone     string
}

// Line is one line of the document.
type Line struct {
	Description string
	Quantity    Value[string] // as written, e.g. "1" or "2,5" normalised to "2.5"
	Price       Value[Amount]
	// Total is the line total as printed, incl. or excl. VAT as the document
	// states (Extraction.PricesInclTax).
	Total   Value[Amount]
	TaxRate Value[string] // percentage such as "21", "9", "0"
}

// VAT is the VAT of one rate.
type VAT struct {
	Rate    string // percentage such as "21"
	Taxable Amount
	Tax     Amount
	// ReverseCharge is set when the buyer accounts for the VAT: a reverse
	// charge or an intra-community supply exempt in the seller's country.
	ReverseCharge bool
}

// AddsUp tells whether the VAT is its rate of the taxable amount.
func (v VAT) AddsUp() bool {
	if v.ReverseCharge {
		return v.Tax == 0 || taxFits(v.Taxable, v.Tax, v.Rate)
	}
	return taxFits(v.Taxable, v.Tax, v.Rate)
}

// Extraction is everything read from one document.
type Extraction struct {
	Source Source
	Kind   Value[Kind]
	// KindWords are the words the kind was told by, as printed.
	KindWords     []string
	Supplier      Supplier
	SupplierFound Confidence // how sure the supplier identification is
	// NameUnbacked is set when only one of several readings read the
	// supplier's name and nothing else speaks for it: it may be noise.
	NameUnbacked  bool
	Reference     Value[string]
	Date          Value[time.Time]
	DueDate       Value[time.Time]
	Currency      Value[string] // ISO 4217
	PricesInclTax Value[bool]
	// PricesFrom tells what PricesInclTax was told by, when known.
	PricesFrom   PricesFrom
	TotalInclTax Value[Amount]
	TotalExclTax Value[Amount]
	VAT          []VAT
	Lines        []Line
	// PaymentReference is a structured payment reference (e.g. RF or Dutch
	// betalingskenmerk) for paying and bank matching.
	PaymentReference Value[string]
	// Text is the text the values come from: of several readings of a file,
	// the one the rules made most of.
	Text string
}

// Good tells whether the rules read enough to fill in a document without
// asking the AI model: a total and a date, both certain.
func (e Extraction) Good() bool {
	return e.TotalInclTax.Found && e.TotalInclTax.Confidence == Certain &&
		e.Date.Found && e.Date.Confidence == Certain
}
