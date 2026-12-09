package mbimport_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/vat"
)

// dutchShop is a Dutch shop's codes as they are seeded, each with its key
// as its id, OSS codes included.
func dutchShop() []vat.Code {
	codes := vat.SeedFor("NL", "nl")
	for i := range codes {
		codes[i].ID = codes[i].Key
	}
	return codes
}

func rate(name, pct, kind string, country ...string) mbimport.TaxRate {
	t := mbimport.TaxRate{ID: "r", Name: name, Percentage: mbimport.Decimal(pct), TaxRateType: kind}
	if len(country) > 0 {
		t.Country = &country[0]
	}
	return t
}

func TestClassOf(t *testing.T) {
	cases := map[string]mbimport.RateClass{
		"21% btw":                         mbimport.ClassPlain,
		"9% VAT":                          mbimport.ClassPlain,
		"0% btw":                          mbimport.ClassPlain,
		"Btw verlegd":                     mbimport.ClassReverse,
		"VAT reverse-charged":             mbimport.ClassReverse,
		"Btw verlegd binnen de EU":        mbimport.ClassEU,
		"Intracommunautaire levering":     mbimport.ClassEU,
		"ICP levering":                    mbimport.ClassEU,
		"21% btw binnen EU":               mbimport.ClassEU,
		"Diensten binnen de EU":           mbimport.ClassEUServices,
		"EU services, reverse charge":     mbimport.ClassEUServices,
		"Export buiten de EU":             mbimport.ClassOutsideEU,
		"Btw buiten de EU":                mbimport.ClassOutsideEU,
		"21% btw op invoer":               mbimport.ClassOutsideEU,
		"Import outside the EU":           mbimport.ClassOutsideEU,
		"Vrijgesteld van btw":             mbimport.ClassExempt,
		"Btw-vrijgesteld":                 mbimport.ClassExempt,
		"Exempt":                          mbimport.ClassExempt,
		"Geen btw":                        mbimport.ClassNone,
		"No VAT":                          mbimport.ClassNone,
		"Neutral (europe-wide campaign)":   mbimport.ClassPlain,
		"Leveringen naar Europese landen": mbimport.ClassPlain,
	}
	for name, want := range cases {
		assert.Equal(t, want, mbimport.ClassOf(name), name)
	}
}

func TestMatchVATCode_DutchShopIsClearForEveryCommonRate(t *testing.T) {
	codes := dutchShop()
	cases := []struct {
		rate mbimport.TaxRate
		want string
	}{
		{rate("21% btw", "21.0", "sales_invoice"), "sales_high"},
		{rate("9% btw", "9.0", "sales_invoice"), "sales_low"},
		{rate("0% btw", "0.0", "sales_invoice"), "sales_zero"},
		{rate("Btw verlegd", "0.0", "sales_invoice"), "sales_reverse"},
		{rate("Btw verlegd binnen de EU", "0.0", "sales_invoice"), "sales_eu"},
		{rate("Diensten binnen de EU", "0.0", "sales_invoice"), "sales_eu_services"},
		{rate("Export buiten de EU", "0.0", "sales_invoice"), "sales_export"},
		{rate("Vrijgesteld van btw", "0.0", "sales_invoice"), "sales_exempt"},
		{rate("Geen btw", "0.0", "sales_invoice"), "sales_exempt"},
		{rate("21% btw", "21.0", "purchase_invoice"), "purchase_high"},
		{rate("9% btw", "9.0", "purchase_invoice"), "purchase_low"},
		{rate("0% btw", "0.0", "purchase_invoice"), "purchase_none"},
		{rate("Geen btw", "0.0", "purchase_invoice"), "purchase_none"},
		{rate("21% btw verlegd", "21.0", "purchase_invoice"), "purchase_reverse_high"},
		{rate("9% btw verlegd", "9.0", "purchase_invoice"), "purchase_reverse_low"},
		{rate("21% btw binnen de EU", "21.0", "purchase_invoice"), "purchase_eu_high"},
		{rate("9% btw binnen de EU", "9.0", "purchase_invoice"), "purchase_eu_low"},
		{rate("21% btw buiten de EU", "21.0", "purchase_invoice"), "purchase_import_high"},
		{rate("21% btw privégebruik", "21.0", "general_journal_document"), "journal_private_use"},
		{rate("21% btw", "21.0", "sales_invoice", "NL"), "sales_high"},
		{rate("21% BTW België", "21.0", "sales_invoice", "BE"), "oss_be_standard"},
		{rate("19% MwSt", "19.0", "sales_invoice", "DE"), "oss_de_standard"},
	}
	for _, c := range cases {
		id, ambiguous, ok := mbimport.MatchVATCode(codes, c.rate, "NL")
		require.True(t, ok, c.rate.Name)
		assert.Equal(t, c.want, id, c.rate.Name+" "+c.rate.TaxRateType)
		assert.False(t, ambiguous, c.rate.Name+" "+c.rate.TaxRateType)
	}
}

func TestMatchVATCode_ShopCodesAndAmbiguity(t *testing.T) {
	codes := []vat.Code{
		{ID: "own-a", Name: "Zero rated A", Kind: vat.Sales, RateBasisPoints: 0, Active: true, Position: 2},
		{ID: "own-b", Name: "Zero rated B", Kind: vat.Sales, RateBasisPoints: 0, Active: true, Position: 1},
		{ID: "own-old", Name: "6% btw", Kind: vat.Sales, RateBasisPoints: 600, Active: false, Position: 3},
	}
	id, ambiguous, ok := mbimport.MatchVATCode(codes, rate("Zero rated A", "0", "sales_invoice"), "NL")
	assert.Equal(t, []any{"own-a", false, true}, []any{id, ambiguous, ok}, "the same name decides")

	id, ambiguous, ok = mbimport.MatchVATCode(codes, rate("Something else", "0", "sales_invoice"), "NL")
	assert.Equal(t, []any{"own-b", true, true}, []any{id, ambiguous, ok}, "still unclear: the first by position, with a warning")

	id, ambiguous, ok = mbimport.MatchVATCode(codes, rate("6% btw", "6.0", "sales_invoice"), "NL")
	assert.Equal(t, []any{"own-old", false, true}, []any{id, ambiguous, ok}, "an inactive code of the shop with the rate is reused")

	_, _, ok = mbimport.MatchVATCode(codes, rate("6% btw", "6.0", "purchase_invoice"), "NL")
	assert.False(t, ok)
}

func TestMissingCode(t *testing.T) {
	cases := []struct {
		rate    mbimport.TaxRate
		kind    vat.Kind
		bp      int
		boxes   []string
		country string
	}{
		{rate("6% btw", "6.0", "sales_invoice"), vat.Sales, 600, []string{"1b"}, ""},
		{rate("6% btw", "6.0", "purchase_invoice"), vat.Purchase, 600, []string{"5b"}, ""},
		{rate("6% btw verlegd", "6.0", "purchase_invoice"), vat.Purchase, 600, []string{"2a", "5b"}, ""},
		{rate("Btw verlegd", "0", "purchase_invoice"), vat.Purchase, 0, []string{"2a", "5b"}, ""},
		{rate("Intracommunautair 0%", "0", "purchase_invoice"), vat.Purchase, 0, []string{"4b", "5b"}, ""},
		{rate("Geen btw (oud)", "0", "general_journal_document"), vat.Journal, 0, []string{}, ""},
		{rate("Reduced Belgium", "6.0", "sales_invoice", "BE"), vat.Sales, 600, []string{}, "BE"},
	}
	for _, c := range cases {
		code, ok := mbimport.MissingCode(c.rate, "NL")
		require.True(t, ok, c.rate.Name)
		assert.Equal(t, c.rate.Name, code.Name)
		assert.Equal(t, c.kind, code.Kind, c.rate.Name)
		assert.Equal(t, c.bp, code.RateBasisPoints, c.rate.Name)
		assert.Equal(t, c.boxes, code.Boxes, c.rate.Name)
		assert.Equal(t, c.country, code.Country, c.rate.Name)
		assert.True(t, code.Active, "lines may only use active codes")
		assert.NoError(t, code.Validate())
	}
	_, ok := mbimport.MissingCode(rate("broken", "abc", "sales_invoice"), "NL")
	assert.False(t, ok)
	nameless, ok := mbimport.MissingCode(rate("", "6", "sales_invoice"), "NL")
	require.True(t, ok)
	assert.Equal(t, "6% (Moneybird)", nameless.Name)
}

func TestDescribeRate(t *testing.T) {
	assert.Equal(t, `6% "6% btw", sales`, mbimport.DescribeRate(rate("6% btw", "6.0", "sales_invoice")))
	assert.Equal(t, `21% "Btw buiten de EU", purchases`, mbimport.DescribeRate(rate("Btw buiten de EU", "21", "purchase_invoice")))
	assert.Equal(t, `9.5% "x", journal`, mbimport.DescribeRate(rate("x", "9.5", "general_journal_document")))
}
