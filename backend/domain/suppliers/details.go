package suppliers

import (
	"strings"

	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrInvalidIBAN = errs.New("SUPPLIER_INVALID_IBAN", "IBAN is not valid")
	ErrInvalidBIC  = errs.New("SUPPLIER_INVALID_BIC", "BIC must be 8 or 11 letters and digits")
)

// Details are what incoming invoices and payments need from a supplier:
// its address (Supplier.Country is the country), tax ids and bank
// account. All optional.
type Details struct {
	Address1  string
	Address2  string
	Postcode  string
	City      string
	VATNumber string
	KVKNumber string
	IBAN      string
	BIC       string
}

// VAT numbers are written with spaces and dots too.
var vatSeparators = strings.NewReplacer(" ", "", ".", "", "-", "")

// Normalized trims the fields and normalizes the VAT number, IBAN and BIC.
func (d Details) Normalized() Details {
	return Details{
		Address1:  strings.TrimSpace(d.Address1),
		Address2:  strings.TrimSpace(d.Address2),
		Postcode:  strings.TrimSpace(d.Postcode),
		City:      strings.TrimSpace(d.City),
		VATNumber: strings.ToUpper(vatSeparators.Replace(d.VATNumber)),
		KVKNumber: strings.TrimSpace(d.KVKNumber),
		IBAN:      bank.NormalizeIBAN(d.IBAN),
		BIC:       bank.NormalizeBIC(d.BIC),
	}
}

// Validate checks normalized details.
func (d Details) Validate() error {
	if d.IBAN != "" && !bank.ValidIBAN(d.IBAN) {
		return ErrInvalidIBAN
	}
	if d.BIC != "" && !bank.ValidBIC(d.BIC) {
		return ErrInvalidBIC
	}
	return nil
}
