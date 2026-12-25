// Package mbimport holds the pure part of the one-off importer that copies
// a Moneybird administration into a shop: the records as Moneybird's API
// writes them, how their amounts, dates, ledger accounts, tax rates and
// contacts are read, and the import job's progress.
//
// Moneybird is a trademark of its owner. CommerceOS is not affiliated with
// Moneybird; the importer only reads a shop's own administration with the
// API token the shop gives it.
package mbimport

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

// ID is a Moneybird id, which its API writes as a string or a number (18
// digits, too many for a float64); null and "" read as no id.
type ID string

// UnmarshalJSON implements json.Unmarshaler.
func (m *ID) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*m = ID(strings.TrimSpace(s))
		return nil
	}
	if string(b) == "null" {
		*m = ""
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*m = ID(n)
	return nil
}

// Ref is an optional id: "" when absent.
func Ref(m *ID) ID {
	if m == nil {
		return ""
	}
	return *m
}

// Decimal is an amount Moneybird writes as a string or a number.
type Decimal string

// UnmarshalJSON implements json.Unmarshaler; null reads as "".
func (d *Decimal) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(bytes.TrimSpace(b)), `"`)
	if s == "null" {
		s = ""
	}
	*d = Decimal(s)
	return nil
}

// Text is an optional text, "" when absent or blank.
func Text(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

// LedgerAccount is a Moneybird ledger account (category).
type LedgerAccount struct {
	ID          ID      `json:"id"`
	Name        string  `json:"name"`
	AccountType string  `json:"account_type"`
	AccountID   *string `json:"account_id"`
	Taxonomy    *struct {
		Code string `json:"code"`
	} `json:"taxonomy_item"`
	FinancialAccountID *ID `json:"financial_account_id"`
	// ParentID is the account this one sits under, such as an asset's
	// accumulated depreciation under the asset.
	ParentID *ID `json:"parent_id"`
}

// TaxRate is a Moneybird tax rate.
type TaxRate struct {
	ID          ID      `json:"id"`
	Name        string  `json:"name"`
	Percentage  Decimal `json:"percentage"`
	TaxRateType string  `json:"tax_rate_type"`
	Country     *string `json:"country"`
}

// Contact is a Moneybird contact: a customer, a supplier or both.
type Contact struct {
	ID                  ID      `json:"id"`
	CompanyName         *string `json:"company_name"`
	Firstname           *string `json:"firstname"`
	Lastname            *string `json:"lastname"`
	Address1            *string `json:"address1"`
	Address2            *string `json:"address2"`
	Zipcode             *string `json:"zipcode"`
	City                *string `json:"city"`
	Country             *string `json:"country"`
	Phone               *string `json:"phone"`
	Email               *string `json:"email"`
	SendInvoicesToEmail *string `json:"send_invoices_to_email"`
	CustomerID          *string `json:"customer_id"`
	TaxNumber           *string `json:"tax_number"`
	ChamberOfCommerce   *string `json:"chamber_of_commerce"`
	SepaIBAN            *string `json:"sepa_iban"`
	// CreatedAt is when the contact was made in Moneybird.
	CreatedAt *time.Time `json:"created_at"`
}

// Detail is a line of an invoice or purchase document.
type Detail struct {
	ID              ID      `json:"id"`
	LedgerAccountID *ID     `json:"ledger_account_id"`
	TaxRateID       *ID     `json:"tax_rate_id"`
	AmountDecimal   Decimal `json:"amount_decimal"`
	Description     *string `json:"description"`
	Price           Decimal `json:"price"`
	// TotalExclTaxWithDiscount is the line's net after discount as
	// Moneybird worked it out, unrounded, in the document's currency;
	// _Base in the administration's. A sales invoice's and a sale
	// invoiced elsewhere's lines have it; "" where a record lacks it.
	TotalExclTaxWithDiscount     Decimal `json:"total_price_excl_tax_with_discount"`
	TotalExclTaxWithDiscountBase Decimal `json:"total_price_excl_tax_with_discount_base"`
}

// TaxTotal is what a sales document charged at one tax rate: the amount
// it is charged on (Taxable) and its VAT (Tax), in the document's currency
// and (Base) in the administration's.
type TaxTotal struct {
	TaxRateID   ID      `json:"tax_rate_id"`
	Taxable     Decimal `json:"taxable_amount"`
	TaxableBase Decimal `json:"taxable_amount_base"`
	Tax         Decimal `json:"tax_amount"`
	TaxBase     Decimal `json:"tax_amount_base"`
}

// Payment is money received or paid on a document.
type Payment struct {
	ID          ID      `json:"id"`
	PaymentDate string  `json:"payment_date"`
	Price       Decimal `json:"price"`
	// PriceBase is Price in the administration's currency.
	PriceBase Decimal `json:"price_base"`
	// InvoiceType and InvoiceID name the document paid: "SalesInvoice",
	// "Document" (a purchase invoice, receipt or sale invoiced
	// elsewhere) or "VatDocument" (a VAT return).
	InvoiceType string `json:"invoice_type"`
	InvoiceID   ID     `json:"invoice_id"`
	// FinancialMutationID is the bank transaction the payment came with;
	// nil for one booked without (marked paid, paid from another
	// account).
	FinancialMutationID *ID `json:"financial_mutation_id"`
	// LedgerAccountID is where the money went or came from: the bank's
	// own account, or the account it was booked on.
	LedgerAccountID *ID `json:"ledger_account_id"`
}

// Booking is part of a bank transaction booked on a ledger account.
type Booking struct {
	LedgerAccountID ID      `json:"ledger_account_id"`
	Price           Decimal `json:"price"`
}

// Attachment is a file kept with a document.
type Attachment struct {
	ID          ID     `json:"id"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
}

// SalesInvoice is an invoice the administration sent.
type SalesInvoice struct {
	ID                     ID      `json:"id"`
	ContactID              *ID     `json:"contact_id"`
	InvoiceID              *string `json:"invoice_id"`
	State                  string  `json:"state"`
	InvoiceDate            *string `json:"invoice_date"`
	DueDate                *string `json:"due_date"`
	Reference              *string `json:"reference"`
	Currency               *string `json:"currency"`
	PricesAreInclTax       *bool   `json:"prices_are_incl_tax"`
	OriginalSalesInvoiceID *ID     `json:"original_sales_invoice_id"`
	// Total and TotalBase are the total in the invoice's currency and in
	// the administration's: together they are the rate it was booked at.
	Total     Decimal `json:"total_price_incl_tax"`
	TotalBase Decimal `json:"total_price_incl_tax_base"`
	// TotalExclTax is the total without VAT (Base: see Total).
	TotalExclTax     Decimal `json:"total_price_excl_tax"`
	TotalExclTaxBase Decimal `json:"total_price_excl_tax_base"`
	// TaxTotals are what it charged per tax rate.
	TaxTotals []TaxTotal `json:"tax_totals"`
	// Discount is a discount on the whole invoice, in percent.
	Discount Decimal `json:"discount"`
	// Contact is the contact Moneybird writes into the invoice.
	Contact  *Contact  `json:"contact"`
	Details  []Detail  `json:"details"`
	Payments []Payment `json:"payments"`
}

// Sent is false for a draft or a planned invoice, which never left.
func (i SalesInvoice) Sent() bool { return i.State != "draft" && i.State != "scheduled" }

// ExternalSalesInvoice is a sale invoiced elsewhere (a till, a webshop)
// and booked in Moneybird; its reference is the number it was given there.
type ExternalSalesInvoice struct {
	ID               ID      `json:"id"`
	ContactID        *ID     `json:"contact_id"`
	Reference        *string `json:"reference"`
	Date             *string `json:"date"`
	DueDate          *string `json:"due_date"`
	State            string  `json:"state"`
	Currency         *string `json:"currency"`
	PricesAreInclTax *bool   `json:"prices_are_incl_tax"`
	// Total and TotalBase: see SalesInvoice.
	Total     Decimal `json:"total_price_incl_tax"`
	TotalBase Decimal `json:"total_price_incl_tax_base"`
	// TotalExclTax and TaxTotals: see SalesInvoice.
	TotalExclTax     Decimal    `json:"total_price_excl_tax"`
	TotalExclTaxBase Decimal    `json:"total_price_excl_tax_base"`
	TaxTotals        []TaxTotal `json:"tax_totals"`
	// Contact is the contact Moneybird writes into the invoice.
	Contact     *Contact     `json:"contact"`
	Details     []Detail     `json:"details"`
	Payments    []Payment    `json:"payments"`
	Attachments []Attachment `json:"attachments"`
}

// Booked is false for one not finished in Moneybird yet, which its books
// leave out.
func (i ExternalSalesInvoice) Booked() bool { return i.State != "new" && i.State != "draft" }

// PurchaseDocument is a purchase invoice or a receipt.
type PurchaseDocument struct {
	ID               ID      `json:"id"`
	ContactID        *ID     `json:"contact_id"`
	Reference        *string `json:"reference"`
	Date             *string `json:"date"`
	DueDate          *string `json:"due_date"`
	Currency         *string `json:"currency"`
	PricesAreInclTax *bool   `json:"prices_are_incl_tax"`
	State            string  `json:"state"`
	// Total and TotalBase: see SalesInvoice.
	Total     Decimal `json:"total_price_incl_tax"`
	TotalBase Decimal `json:"total_price_incl_tax_base"`
	// Contact is the contact Moneybird writes into the document.
	Contact     *Contact     `json:"contact"`
	Details     []Detail     `json:"details"`
	Payments    []Payment    `json:"payments"`
	Attachments []Attachment `json:"attachments"`
}

// FinancialAccount is a bank, cash or payment provider account.
type FinancialAccount struct {
	ID         ID      `json:"id"`
	Type       string  `json:"type"`
	Name       *string `json:"name"`
	Identifier *string `json:"identifier"`
	Currency   *string `json:"currency"`
	Active     *bool   `json:"active"`
}

// FinancialMutation is a transaction on a financial account.
type FinancialMutation struct {
	ID                  ID      `json:"id"`
	FinancialAccountID  ID      `json:"financial_account_id"`
	Date                string  `json:"date"`
	Message             *string `json:"message"`
	Amount              Decimal `json:"amount"`
	ContraAccountName   *string `json:"contra_account_name"`
	ContraAccountNumber *string `json:"contra_account_number"`
	// Payments are the documents the transaction paid, Bookings what of
	// it was booked on a ledger account.
	Payments []Payment `json:"payments"`
	Bookings []Booking `json:"ledger_account_bookings"`
}

// Asset is a fixed asset with its depreciation plan.
type Asset struct {
	ID              ID      `json:"id"`
	Name            string  `json:"name"`
	LedgerAccountID *ID     `json:"ledger_account_id"`
	PurchaseDate    string  `json:"purchase_date"`
	PurchaseValue   Decimal `json:"purchase_value"`
	Plan            *struct {
		Active              bool    `json:"active"`
		LifespanInYears     Decimal `json:"lifespan_in_years"`
		ResidualValue       Decimal `json:"residual_value"`
		MonthlyDepreciation Decimal `json:"monthly_depreciation"`
	} `json:"value_change_plan"`
	// ValueChanges are what Moneybird wrote off so far, month by month.
	ValueChanges []ValueChange `json:"value_changes"`
	// Sources are the purchase lines the asset was bought with.
	Sources []struct {
		DetailID ID `json:"detail_id"`
	} `json:"sources"`
	Disposal json.RawMessage `json:"disposal"`
}

// ValueChange is a change of an asset's value: "linear" for a month of
// depreciation (a negative amount).
type ValueChange struct {
	Type   string  `json:"type"`
	Date   string  `json:"date"`
	Amount Decimal `json:"amount"`
}

// Disposed tells whether Moneybird has the asset sold or scrapped.
func (a Asset) Disposed() bool {
	d := bytes.TrimSpace(a.Disposal)
	return len(d) > 0 && string(d) != "null"
}

// Administration is an administration the token can read.
type Administration struct {
	ID, Name, Country, Currency string
}

// Version is a record's id with the version Moneybird gives it.
type Version struct {
	ID      ID
	Version int64
}
