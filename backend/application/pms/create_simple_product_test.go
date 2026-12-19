package pms_test

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	apppms "github.com/adirkuhn/commerceos/application/pms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

// newOneTxMockDB expects exactly one transaction, ending in commit or
// rollback: a second Begin (a product, variant or SKU written in its own
// transaction) fails the test.
func newOneTxMockDB(t *testing.T, commit bool) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	mockDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { mockDB.Close() })
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB}), &gorm.Config{})
	require.NoError(t, err)
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
	if commit {
		mock.ExpectCommit()
	} else {
		mock.ExpectRollback()
	}
	return gormDB, mock
}

type simpleProductFixture struct {
	products *stubProductRepo
	variants *stubVariantRepo
	skus     *stubSKURepo
	outbox   *stubOutboxRepo
}

func newSimpleProductUC(db *gorm.DB) (*apppms.CreateSimpleProductUseCase, simpleProductFixture) {
	f := simpleProductFixture{
		products: &stubProductRepo{product: &pmsDomain.Product{ID: "p1"}},
		variants: &stubVariantRepo{},
		skus:     &stubSKURepo{},
		outbox:   &stubOutboxRepo{},
	}
	uc := apppms.NewCreateSimpleProductUseCase(db,
		apppms.NewCreateProductUseCase(db, f.products, f.outbox),
		apppms.NewCreateVariantUseCase(db, f.products, f.variants, f.outbox),
		apppms.NewCreateSKUUseCase(db, f.variants, f.skus, &stubSKUPriceHistoryRepo{}, f.outbox),
	)
	return uc, f
}

func simpleProductInput() apppms.CreateSimpleProductInput {
	return apppms.CreateSimpleProductInput{
		Product: apppms.CreateProductInput{Name: "Linen towel", Status: pmsDomain.ProductStatusDraft},
		SKU: &apppms.CreateSKUInput{SKUCode: "TOWEL-1", PriceMinorUnits: 1250, CurrencyCode: "EUR",
			Status: pmsDomain.SKUStatusActive},
	}
}

func TestCreateSimpleProduct_writesProductVariantAndSKUInOneTransaction(t *testing.T) {
	db, mock := newOneTxMockDB(t, true)
	uc, f := newSimpleProductUC(db)

	detail, err := uc.Execute(context.Background(), simpleProductInput())

	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	assert.Equal(t, "Linen towel", detail.Product.Name)
	assert.False(t, detail.Product.HasVariants)
	require.Len(t, detail.Variants, 1)
	assert.Equal(t, "Linen towel", detail.Variants[0].Variant.Name, "the default variant takes the product's name")
	require.Len(t, detail.Variants[0].SKUs, 1)
	assert.Equal(t, "TOWEL-1", detail.Variants[0].SKUs[0].SKUCode)
	assert.Equal(t, detail.Variants[0].Variant.ID, f.skus.created.VariantID)
	// The same events the three separate calls raise.
	assert.Equal(t, []string{"pms.product.changed", "pms.product.changed", "pms.product.changed"}, f.outbox.calls)
}

func TestCreateSimpleProduct_withoutSKUMakesTheVariantOnly(t *testing.T) {
	db, mock := newOneTxMockDB(t, true)
	uc, f := newSimpleProductUC(db)
	in := simpleProductInput()
	in.SKU = nil
	in.VariantName = "Default"

	detail, err := uc.Execute(context.Background(), in)

	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	require.Len(t, detail.Variants, 1)
	assert.Equal(t, "Default", detail.Variants[0].Variant.Name)
	assert.Empty(t, detail.Variants[0].SKUs)
	assert.Nil(t, f.skus.created)
	assert.Len(t, f.outbox.calls, 2)
}

// A SKU code already in use fails the SKU step after the product and the
// variant were written: the one transaction rolls back, so neither stays.
func TestCreateSimpleProduct_rollsBackWhenTheSKUFails(t *testing.T) {
	db, mock := newOneTxMockDB(t, false)
	uc, f := newSimpleProductUC(db)
	f.skus.findByCodeResult = &pmsDomain.SKU{ID: "other", SKUCode: "TOWEL-1"}

	detail, err := uc.Execute(context.Background(), simpleProductInput())

	require.ErrorIs(t, err, pmsDomain.ErrDuplicateSKUCode)
	assert.Nil(t, detail)
	assert.True(t, f.variants.createCalled, "the variant was written inside the transaction that rolled back")
	require.NoError(t, mock.ExpectationsWereMet())
}

// An invalid SKU is refused before anything is written.
func TestCreateSimpleProduct_rejectsAnInvalidSKUBeforeWriting(t *testing.T) {
	mockDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { mockDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB}), &gorm.Config{})
	require.NoError(t, err)
	uc, f := newSimpleProductUC(db)
	in := simpleProductInput()
	sale := int64(5000)
	in.SKU.SalePriceMinorUnits = &sale

	_, err = uc.Execute(context.Background(), in)

	require.ErrorIs(t, err, pmsDomain.ErrSalePriceExceedsPrice)
	assert.False(t, f.variants.createCalled)
	require.NoError(t, mock.ExpectationsWereMet())
}

// A product with variants is made with the variants manager, not here.
func TestCreateSimpleProduct_ignoresHasVariants(t *testing.T) {
	db, _ := newOneTxMockDB(t, true)
	uc, _ := newSimpleProductUC(db)
	in := simpleProductInput()
	in.Product.HasVariants = true
	in.Product.SyncVariantsAsWooVariations = true

	detail, err := uc.Execute(context.Background(), in)

	require.NoError(t, err)
	assert.False(t, detail.Product.HasVariants)
	assert.False(t, detail.Product.SyncVariantsAsWooVariations)
}
