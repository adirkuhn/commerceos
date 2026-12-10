package bookkeeping_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/locale"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
)

func TestImportVATCodes_addsTheCountrysCodesAndMakesItTheTaxCountry(t *testing.T) {
	repo := &stubVATRepo{}
	shop := &stubSettings{s: settingsDomain.TenantSettings{Language: locale.Dutch}}
	outbox := &eventrecordtest.Outbox{}
	uc := appbookkeeping.NewImportVATCodesUseCase(newMockGormDB(t), repo, shop, outbox)

	codes, err := uc.Execute(shopCtx(), "nl")

	require.NoError(t, err)
	assert.Len(t, codes, len(vat.SeedFor("NL", "nl")))
	assert.Equal(t, "21% btw", codes[0].Name, "named in the shop's language")
	assert.Equal(t, "NL", shop.saved.DefaultTaxCountry)
	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, events.VATCodesSeeded.Subject, e.Subject)
	assert.Equal(t, map[string]any{"country": "NL", "count": float64(len(codes))}, e.Data())
}

func TestImportVATCodes_againAddsOnlyWhatIsMissingAndKeepsTheDefault(t *testing.T) {
	repo := &stubVATRepo{codes: []vat.Code{
		{ID: "own", Name: "6% old rate", Kind: vat.Sales, RateBasisPoints: 600, Boxes: []string{"1b"}, Active: true, IsDefault: true},
		{ID: "x", Key: "sales_high", Name: "21%", Kind: vat.Sales, RateBasisPoints: 2100, Active: true},
	}}
	uc := appbookkeeping.NewImportVATCodesUseCase(newMockGormDB(t), repo, dutchShop(), &eventrecordtest.Outbox{})

	_, err := uc.Execute(shopCtx(), "NL")

	require.NoError(t, err)
	assert.Len(t, repo.created, len(vat.SeedFor("NL", "en"))-1, "sales_high was there already")
	for _, c := range repo.created {
		assert.NotEqual(t, "sales_high", c.Key)
		assert.False(t, c.IsDefault, "the shop keeps its default")
	}
}

// A default that reports to no box of the VAT return (left by an old
// tax-class sync) gives way to the country's own default.
func TestImportVATCodes_aBoxlessDefaultGivesWayToTheCountrysDefault(t *testing.T) {
	repo := &stubVATRepo{codes: []vat.Code{
		{ID: "woo-standard", Name: "Standard", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{}, Active: true, IsDefault: true},
	}}
	uc := appbookkeeping.NewImportVATCodesUseCase(newMockGormDB(t), repo, dutchShop(), &eventrecordtest.Outbox{})

	_, err := uc.Execute(shopCtx(), "NL")

	require.NoError(t, err)
	assert.Equal(t, []string{""}, repo.defaultsSet, "taken away before sales_high comes in as the default")
	var defaults []string
	for _, c := range repo.codes {
		if c.IsDefault {
			defaults = append(defaults, c.Key)
		}
	}
	assert.Equal(t, []string{"sales_high"}, defaults, "one default, a coded one")
}

func TestImportVATCodes_aBoxlessDefaultMovesToTheShopsOwnSeededDefault(t *testing.T) {
	repo := &stubVATRepo{codes: []vat.Code{
		{ID: "woo-standard", Name: "Standard", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{}, Active: true, IsDefault: true},
		{ID: "high", Key: "sales_high", Kind: vat.Sales, RateBasisPoints: 2100, Boxes: []string{"1a"}, Active: true},
	}}
	uc := appbookkeeping.NewImportVATCodesUseCase(newMockGormDB(t), repo, dutchShop(), &eventrecordtest.Outbox{})

	_, err := uc.Execute(shopCtx(), "NL")

	require.NoError(t, err)
	assert.Equal(t, []string{"high"}, repo.defaultsSet)
	for _, c := range repo.created {
		assert.False(t, c.IsDefault)
	}
}

func TestImportVATCodes_unsupportedCountry(t *testing.T) {
	uc := appbookkeeping.NewImportVATCodesUseCase(newMockGormDB(t), &stubVATRepo{}, dutchShop(), &eventrecordtest.Outbox{})

	_, err := uc.Execute(shopCtx(), "BR")

	assert.ErrorIs(t, err, vat.ErrUnsupportedCountry)
}

func TestTaxCountries_whatEachCountryBrings(t *testing.T) {
	got := appbookkeeping.TaxCountries()

	require.NotEmpty(t, got)
	assert.Equal(t, appbookkeeping.TaxCountry{Country: "NL", VATCodes: true, ChartSchemes: []string{"nl-rgs-3.8"}}, got[0])
}
