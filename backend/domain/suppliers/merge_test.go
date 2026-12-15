package suppliers_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/suppliers"
)

func TestSupplier_MergedWith(t *testing.T) {
	lead, term := 5, 30
	keep := suppliers.Supplier{ID: "k", Name: "Groothandel Noord", Status: suppliers.SupplierStatusInactive, Notes: "ours",
		Details: suppliers.Details{Address1: "Haven 1", City: "Delfzijl", IBAN: "NL91ABNA0417164300"}}
	drop := suppliers.Supplier{ID: "d", Name: "Groothandel Noord BV", Email: "facturen@noord.nl", Country: "DE", Status: suppliers.SupplierStatusActive,
		Notes: "theirs", LeadTimeDays: &lead, PaymentTermDays: &term,
		Details: suppliers.Details{Address1: "Elders 2", City: "Emden", VATNumber: "NL123456782B01", KVKNumber: "12345678",
			IBAN: "NL02RABO0123456789", BIC: "RABONL2U"}}
	got := keep.MergedWith(drop)
	assert.Equal(t, "Groothandel Noord", got.Name)
	assert.Equal(t, "facturen@noord.nl", got.Email)
	assert.Equal(t, suppliers.SupplierStatusInactive, got.Status)
	assert.Equal(t, "ours", got.Notes)
	assert.Equal(t, "Haven 1", got.Details.Address1)
	assert.Equal(t, "Delfzijl", got.Details.City)
	assert.Equal(t, "NL91ABNA0417164300", got.Details.IBAN)
	assert.Empty(t, got.Details.BIC, "no BIC of another account")
	assert.Equal(t, "NL123456782B01", got.Details.VATNumber)
	assert.Equal(t, "12345678", got.Details.KVKNumber)
	assert.Equal(t, &lead, got.LeadTimeDays)
	assert.Equal(t, &term, got.PaymentTermDays)
	assert.Empty(t, got.Country, "not the country of another address")

	empty := suppliers.Supplier{Name: "X"}.MergedWith(drop)
	assert.Equal(t, "Elders 2", empty.Details.Address1)
	assert.Equal(t, "Emden", empty.Details.City)
	assert.Equal(t, "RABONL2U", empty.Details.BIC)
	assert.Equal(t, "DE", empty.Country)
}
