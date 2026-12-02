package ubl

import "encoding/xml"

// The UBL elements written, in the order the schema wants them.

var vatScheme = taxScheme{ID: "VAT"}

type document struct {
	XMLName xml.Name
	XMLNS   string `xml:"xmlns,attr"`
	CBC     string `xml:"xmlns:cbc,attr"`
	CAC     string `xml:"xmlns:cac,attr"`

	CustomizationID    string            `xml:"cbc:CustomizationID"`
	ProfileID          string            `xml:"cbc:ProfileID"`
	ID                 string            `xml:"cbc:ID"`
	IssueDate          string            `xml:"cbc:IssueDate"`
	DueDate            string            `xml:"cbc:DueDate,omitempty"`
	InvoiceTypeCode    string            `xml:"cbc:InvoiceTypeCode,omitempty"`
	CreditNoteTypeCode string            `xml:"cbc:CreditNoteTypeCode,omitempty"`
	Note               string            `xml:"cbc:Note,omitempty"`
	Currency           string            `xml:"cbc:DocumentCurrencyCode"`
	BuyerReference     string            `xml:"cbc:BuyerReference,omitempty"`
	OrderReference     *idOnly           `xml:"cac:OrderReference,omitempty"`
	BillingReference   *billingReference `xml:"cac:BillingReference,omitempty"`
	Attachment         *docReference     `xml:"cac:AdditionalDocumentReference,omitempty"`
	Supplier           party             `xml:"cac:AccountingSupplierParty"`
	Customer           party             `xml:"cac:AccountingCustomerParty"`
	PaymentMeans       *paymentMeans     `xml:"cac:PaymentMeans,omitempty"`
	PaymentTerms       *note             `xml:"cac:PaymentTerms,omitempty"`
	TaxTotal           taxTotal          `xml:"cac:TaxTotal"`
	Totals             monetaryTotal     `xml:"cac:LegalMonetaryTotal"`
	InvoiceLines       []line            `xml:"cac:InvoiceLine,omitempty"`
	CreditNoteLines    []line            `xml:"cac:CreditNoteLine,omitempty"`
}

type idOnly struct {
	ID string `xml:"cbc:ID"`
}

type note struct {
	Note string `xml:"cbc:Note"`
}

type billingReference struct {
	Invoice idOnly `xml:"cac:InvoiceDocumentReference"`
}

type docReference struct {
	ID         string     `xml:"cbc:ID"`
	Attachment attachment `xml:"cac:Attachment"`
}

type attachment struct {
	Binary binary `xml:"cbc:EmbeddedDocumentBinaryObject"`
}

type binary struct {
	MimeCode string `xml:"mimeCode,attr"`
	Filename string `xml:"filename,attr"`
	Value    string `xml:",chardata"`
}

type party struct {
	Party partyBody `xml:"cac:Party"`
}

type partyBody struct {
	Endpoint *schemeID  `xml:"cbc:EndpointID,omitempty"`
	Name     *partyName `xml:"cac:PartyName,omitempty"`
	Address  address    `xml:"cac:PostalAddress"`
	Tax      *partyTax  `xml:"cac:PartyTaxScheme,omitempty"`
	Legal    legal      `xml:"cac:PartyLegalEntity"`
	Contact  *contact   `xml:"cac:Contact,omitempty"`
}

type schemeID struct {
	Scheme string `xml:"schemeID,attr"`
	Value  string `xml:",chardata"`
}

type partyName struct {
	Name string `xml:"cbc:Name"`
}

type address struct {
	Street     string  `xml:"cbc:StreetName,omitempty"`
	Additional string  `xml:"cbc:AdditionalStreetName,omitempty"`
	City       string  `xml:"cbc:CityName,omitempty"`
	Postcode   string  `xml:"cbc:PostalZone,omitempty"`
	Country    country `xml:"cac:Country"`
}

type country struct {
	Code string `xml:"cbc:IdentificationCode"`
}

type partyTax struct {
	CompanyID string    `xml:"cbc:CompanyID"`
	Scheme    taxScheme `xml:"cac:TaxScheme"`
}

type taxScheme struct {
	ID string `xml:"cbc:ID"`
}

type legal struct {
	Name      string    `xml:"cbc:RegistrationName"`
	CompanyID *schemeID `xml:"cbc:CompanyID,omitempty"`
}

type contact struct {
	Name  string `xml:"cbc:Name,omitempty"`
	Phone string `xml:"cbc:Telephone,omitempty"`
	Email string `xml:"cbc:ElectronicMail,omitempty"`
}

type paymentMeans struct {
	Code      string  `xml:"cbc:PaymentMeansCode"`
	PaymentID string  `xml:"cbc:PaymentID,omitempty"`
	Account   account `xml:"cac:PayeeFinancialAccount"`
}

type account struct {
	ID     string  `xml:"cbc:ID"`
	Name   string  `xml:"cbc:Name,omitempty"`
	Branch *idOnly `xml:"cac:FinancialInstitutionBranch,omitempty"`
}

type amount struct {
	Currency string `xml:"currencyID,attr"`
	Value    string `xml:",chardata"`
}

type taxTotal struct {
	Amount    amount        `xml:"cbc:TaxAmount"`
	Subtotals []taxSubtotal `xml:"cac:TaxSubtotal"`
}

type taxSubtotal struct {
	Taxable  amount      `xml:"cbc:TaxableAmount"`
	Tax      amount      `xml:"cbc:TaxAmount"`
	Category taxCategory `xml:"cac:TaxCategory"`
}

type taxCategory struct {
	ID         string    `xml:"cbc:ID"`
	Percent    string    `xml:"cbc:Percent"`
	ReasonCode string    `xml:"cbc:TaxExemptionReasonCode,omitempty"`
	Reason     string    `xml:"cbc:TaxExemptionReason,omitempty"`
	Scheme     taxScheme `xml:"cac:TaxScheme"`
}

type monetaryTotal struct {
	LineExtension amount `xml:"cbc:LineExtensionAmount"`
	TaxExclusive  amount `xml:"cbc:TaxExclusiveAmount"`
	TaxInclusive  amount `xml:"cbc:TaxInclusiveAmount"`
	Payable       amount `xml:"cbc:PayableAmount"`
}

type line struct {
	ID       string    `xml:"cbc:ID"`
	Invoiced *quantity `xml:"cbc:InvoicedQuantity,omitempty"`
	Credited *quantity `xml:"cbc:CreditedQuantity,omitempty"`
	Amount   amount    `xml:"cbc:LineExtensionAmount"`
	Item     item      `xml:"cac:Item"`
	Price    priceOf   `xml:"cac:Price"`
}

type quantity struct {
	Unit  string `xml:"unitCode,attr"`
	Value string `xml:",chardata"`
}

type item struct {
	Name     string      `xml:"cbc:Name"`
	Category taxCategory `xml:"cac:ClassifiedTaxCategory"`
}

type priceOf struct {
	Amount amount    `xml:"cbc:PriceAmount"`
	Base   *quantity `xml:"cbc:BaseQuantity,omitempty"`
}
