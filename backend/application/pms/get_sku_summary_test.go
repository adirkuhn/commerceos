package pms_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apppms "github.com/adirkuhn/commerceos/application/pms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

type stubSKUFinderForSummary struct {
	sku *pmsDomain.SKU
	err error
}

func (s *stubSKUFinderForSummary) FindByID(_ context.Context, _ string) (*pmsDomain.SKU, error) {
	return s.sku, s.err
}

type stubVariantFinderForSummary struct {
	variant *pmsDomain.Variant
	err     error
}

func (s *stubVariantFinderForSummary) FindByID(_ context.Context, _ string) (*pmsDomain.Variant, error) {
	return s.variant, s.err
}

type stubProductFinderForSummary struct {
	product *pmsDomain.Product
	err     error
}

func (s *stubProductFinderForSummary) FindByID(_ context.Context, _ string) (*pmsDomain.Product, error) {
	return s.product, s.err
}

func summaryFixtures() (*stubSKUFinderForSummary, *stubVariantFinderForSummary, *stubProductFinderForSummary) {
	return &stubSKUFinderForSummary{sku: &pmsDomain.SKU{ID: "sku-1", VariantID: "v-1", SKUCode: "FAR-500", PriceMinorUnits: 450, CurrencyCode: "EUR", UnitType: pmsDomain.SKUUnitTypeUnit}},
		&stubVariantFinderForSummary{variant: &pmsDomain.Variant{ID: "v-1", ProductID: "p-1", Name: "500 g"}},
		&stubProductFinderForSummary{product: &pmsDomain.Product{ID: "p-1", Name: "Farofa"}}
}

func TestGetSKUSummary_returnsTheSKUWithItsProductAndVariant(t *testing.T) {
	skus, variants, products := summaryFixtures()
	uc := apppms.NewGetSKUSummaryUseCase(newMockGormDB(t), skus, variants, products)

	got, err := uc.Execute(context.Background(), "sku-1")

	require.NoError(t, err)
	assert.Equal(t, apppms.SKUSummary{
		ID: "sku-1", SKUCode: "FAR-500", ProductID: "p-1", ProductName: "Farofa", VariantID: "v-1", VariantName: "500 g",
		UnitType: pmsDomain.SKUUnitTypeUnit, PriceMinorUnits: 450, CurrencyCode: "EUR",
	}, *got)
}

func TestGetSKUSummary_unknownSKUIsNotFound(t *testing.T) {
	skus, variants, products := summaryFixtures()
	skus.sku, skus.err = nil, pmsDomain.ErrSKUNotFound
	uc := apppms.NewGetSKUSummaryUseCase(newMockGormDB(t), skus, variants, products)

	_, err := uc.Execute(context.Background(), "missing")

	assert.ErrorIs(t, err, pmsDomain.ErrSKUNotFound)
}

func TestGetSKUSummary_passesRepositoryErrorsOn(t *testing.T) {
	boom := errors.New("db down")
	cases := map[string]func(*stubSKUFinderForSummary, *stubVariantFinderForSummary, *stubProductFinderForSummary){
		"sku": func(s *stubSKUFinderForSummary, _ *stubVariantFinderForSummary, _ *stubProductFinderForSummary) {
			s.sku, s.err = nil, boom
		},
		"variant": func(_ *stubSKUFinderForSummary, v *stubVariantFinderForSummary, _ *stubProductFinderForSummary) {
			v.variant, v.err = nil, boom
		},
		"product": func(_ *stubSKUFinderForSummary, _ *stubVariantFinderForSummary, p *stubProductFinderForSummary) {
			p.product, p.err = nil, boom
		},
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			skus, variants, products := summaryFixtures()
			breakIt(skus, variants, products)
			uc := apppms.NewGetSKUSummaryUseCase(newMockGormDB(t), skus, variants, products)

			_, err := uc.Execute(context.Background(), "sku-1")

			assert.ErrorIs(t, err, boom)
		})
	}
}
