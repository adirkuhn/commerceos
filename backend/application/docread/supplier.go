package docread

import (
	"strings"

	"github.com/adirkuhn/commerceos/domain/recognize"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
)

// Self is the shop's own company, never the supplier of what it reads.
func Self(c *settingsDomain.CompanyProfile) recognize.Self {
	if c == nil {
		return recognize.Self{}
	}
	name := strings.TrimSpace(c.LegalName)
	if name == "" {
		name = strings.TrimSpace(c.TradingName)
	}
	s := recognize.Self{
		Name: name, Address1: strings.TrimSpace(c.Address.Street + " " + c.Address.HouseNumber),
		Zipcode: c.Address.PostalCode, VATNumber: c.VATNumber, KVK: c.ChamberOfCommerce, Email: c.Email, Website: c.Website,
	}
	if c.IBAN != "" {
		s.IBANs = []string{c.IBAN}
	}
	return s
}

// MatchSupplier finds the shop's active supplier that a document's sender is,
// and by what; nil when none is.
func MatchSupplier(read recognize.Supplier, all []suppliersDomain.Supplier, self recognize.Self) (*suppliersDomain.Supplier, recognize.MatchedBy) {
	byID := map[string]*suppliersDomain.Supplier{}
	cands := make([]recognize.Candidate, 0, len(all))
	for i, s := range all {
		if s.Status != suppliersDomain.SupplierStatusActive {
			continue
		}
		byID[s.ID] = &all[i]
		cands = append(cands, candidate(s))
	}
	if c, by, ok := recognize.Match(read, cands, self); ok {
		return byID[c.ID], by
	}
	return nil, ""
}

// MatchedOn are all the details of a document's sender that are the
// supplier's.
func MatchedOn(read recognize.Supplier, s suppliersDomain.Supplier) []recognize.MatchedBy {
	return recognize.Matches(read, candidate(s))
}

func candidate(s suppliersDomain.Supplier) recognize.Candidate {
	c := recognize.Candidate{ID: s.ID, Name: s.Name, VATNumber: s.Details.VATNumber, KVK: s.Details.KVKNumber,
		Address1: s.Details.Address1, Zipcode: s.Details.Postcode, Phone: s.Phone}
	if s.Details.IBAN != "" {
		c.IBANs = []string{s.Details.IBAN}
	}
	if s.Email != "" {
		c.Emails = []string{s.Email}
	}
	return c
}

// Unidentified tells whether nothing backs the supplier a reading read: it
// is none of the shop's suppliers (all), the document gives no VAT number,
// KVK number or IBAN, and the name, if any, has no legal form, e-mail
// domain or website of its own. Such a name may be noise, as OCR makes of
// a logo.
func Unidentified(read recognize.Supplier, all []suppliersDomain.Supplier, self recognize.Self) bool {
	if read.VATNumber != "" || read.KVK != "" || read.IBAN != "" || recognize.NameSpeaksForItself(read) {
		return false
	}
	s, _ := MatchSupplier(read, all, self)
	return s == nil
}

// TakeName gives a reading the supplier name the AI read when the rules read
// none or an unbacked one (unidentified: see Unidentified), and tells
// whether it did.
func TakeName(e *recognize.Extraction, name string, unidentified bool) bool {
	name = strings.TrimSpace(name)
	if name == "" || e.Supplier.Name != "" && !e.NameUnbacked && !unidentified {
		return false
	}
	e.Supplier.Name, e.NameUnbacked = name, true
	if e.SupplierFound != recognize.Certain {
		e.SupplierFound = recognize.Uncertain
	}
	return true
}
