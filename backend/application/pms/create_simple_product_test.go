package pms_test

import (
	"context"
	"strings"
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
	keys     *stubCreateKeys
	get      *stubProductGetter
}

// stubCreateKeys is the idempotency keys a create was asked with and the
// products they made.
type stubCreateKeys struct {
	made    map[string]string
	claimed []string
}

func (s *stubCreateKeys) ProductForCreateKey(_ context.Context, key string) (string, error) {
	s.claimed = append(s.claimed, key)
	return s.made[key], nil
}

func (s *stubCreateKeys) RememberCreateKey(_ context.Context, key, productID string) error {
	if s.made == nil {
		s.made = map[string]string{}
	}
	s.made[key] = productID
	return nil
}

type stubProductGetter struct {
	got []string
}

func (s *stubProductGetter) Execute(_ context.Context, id string) (*apppms.ProductDetail, error) {
	s.got = append(s.got, id)
	return &apppms.ProductDetail{Product: pmsDomain.Product{ID: id, Name: "Made before"}}, nil
}

func newSimpleProductUC(db *gorm.DB) (*apppms.CreateSimpleProductUseCase, simpleProductFixture) {
	f := simpleProductFixture{
		products: &stubProductRepo{product: &pmsDomain.Product{ID: "p1"}},
		variants: &stubVariantRepo{},
		skus:     &stubSKURepo{},
		outbox:   &stubOutboxRepo{},
		keys:     &stubCreateKeys{},
		get:      &stubProductGetter{},
	}
	uc := apppms.NewCreateSimpleProductUseCase(db,
		apppms.NewCreateProductUseCase(db, f.products, f.outbox),
		apppms.NewCreateVariantUseCase(db, f.products, f.variants, f.outbox),
		apppms.NewCreateSKUUseCase(db, f.variants, f.skus, &stubSKUPriceHistoryRepo{}, f.outbox),
		f.keys, f.get,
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
	assert.Equal(t, []string{"pms.product.changed", "pms.product.created", "pms.product.changed", "pms.variant.created",
		"pms.product.changed", "pms.sku.created"}, f.outbox.calls)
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
	assert.Equal(t, []string{"pms.product.changed", "pms.product.created", "pms.product.changed", "pms.variant.created"}, f.outbox.calls)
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

// QA5 (#232): a save sent with an idempotency key remembers the product
// it made under that key, in the same transaction.
func TestCreateSimpleProduct_remembersTheProductUnderItsKey(t *testing.T) {
	db, mock := newOneTxMockDB(t, true)
	uc, f := newSimpleProductUC(db)
	in := simpleProductInput()
	in.IdempotencyKey = " form-1 "

	detail, err := uc.Execute(context.Background(), in)

	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	assert.Equal(t, []string{"form-1"}, f.keys.claimed, "the key, trimmed, is held before anything is written")
	assert.Equal(t, map[string]string{"form-1": detail.Product.ID}, f.keys.made)
	assert.Empty(t, f.get.got)
}

// QA5 (#232): the same save sent again (its answer was lost) gets the
// product the first one made back, and makes nothing.
func TestCreateSimpleProduct_aRepeatedKeyGetsTheFirstProductBack(t *testing.T) {
	db, mock := newOneTxMockDB(t, true)
	uc, f := newSimpleProductUC(db)
	f.keys.made = map[string]string{"form-1": "p-first"}
	in := simpleProductInput()
	in.IdempotencyKey = "form-1"

	detail, err := uc.Execute(context.Background(), in)

	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	assert.Equal(t, "p-first", detail.Product.ID)
	assert.Equal(t, []string{"p-first"}, f.get.got)
	assert.False(t, f.variants.createCalled, "nothing made again")
	assert.Nil(t, f.skus.created)
	assert.Empty(t, f.outbox.calls, "no event for a repeat")
}

// Without a key nothing is held or remembered: each save makes a product.
func TestCreateSimpleProduct_withoutAKeyRemembersNothing(t *testing.T) {
	db, _ := newOneTxMockDB(t, true)
	uc, f := newSimpleProductUC(db)

	_, err := uc.Execute(context.Background(), simpleProductInput())

	require.NoError(t, err)
	assert.Empty(t, f.keys.claimed)
	assert.Empty(t, f.keys.made)
}

// A key that is too long or has spaces is refused before anything is
// written.
func TestCreateSimpleProduct_rejectsABadKey(t *testing.T) {
	mockDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { mockDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB}), &gorm.Config{})
	require.NoError(t, err)
	uc, f := newSimpleProductUC(db)
	for _, key := range []string{"two words", strings.Repeat("k", 101)} {
		in := simpleProductInput()
		in.IdempotencyKey = key

		_, err = uc.Execute(context.Background(), in)

		require.ErrorIs(t, err, pmsDomain.ErrProductCreateKey)
	}
	assert.Empty(t, f.keys.claimed)
	require.NoError(t, mock.ExpectationsWereMet())
}
