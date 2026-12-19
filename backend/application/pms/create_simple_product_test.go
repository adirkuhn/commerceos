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
	"github.com/adirkuhn/commerceos/internal/tenant"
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
	made    map[pmsDomain.ProductCreateKey]pmsDomain.ProductMadeWithKey
	claimed []pmsDomain.ProductCreateKey
}

func (s *stubCreateKeys) ProductForCreateKey(_ context.Context, key pmsDomain.ProductCreateKey) (pmsDomain.ProductMadeWithKey, error) {
	s.claimed = append(s.claimed, key)
	return s.made[key], nil
}

func (s *stubCreateKeys) RememberCreateKey(_ context.Context, key pmsDomain.ProductCreateKey, made pmsDomain.ProductMadeWithKey) error {
	if s.made == nil {
		s.made = map[pmsDomain.ProductCreateKey]pmsDomain.ProductMadeWithKey{}
	}
	s.made[key] = made
	return nil
}

// userCtx is a request of user.
func userCtx(user string) context.Context {
	return tenant.WithUserID(context.Background(), user)
}

// remembered is the product the stub remembered under key.
func (s *stubCreateKeys) remembered(t *testing.T, key pmsDomain.ProductCreateKey) pmsDomain.ProductMadeWithKey {
	t.Helper()
	made, ok := s.made[key]
	require.True(t, ok, "key %v remembered", key)
	return made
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

	detail, err := uc.Execute(userCtx("user-a"), in)

	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	key := pmsDomain.ProductCreateKey{UserID: "user-a", Key: "form-1"}
	assert.Equal(t, []pmsDomain.ProductCreateKey{key}, f.keys.claimed, "the user's key, trimmed, is held before anything is written")
	made := f.keys.remembered(t, key)
	assert.Equal(t, detail.Product.ID, made.ProductID)
	assert.NotEmpty(t, made.Fingerprint, "what the request asked for is remembered with the key")
	assert.Empty(t, f.get.got)
}

// QA5 (#232): the same save sent again (its answer was lost) gets the
// product the first one made back, and makes nothing.
func TestCreateSimpleProduct_aRepeatedKeyGetsTheFirstProductBack(t *testing.T) {
	db, mock := newOneTxMockDB(t, true)
	uc, f := newSimpleProductUC(db)
	in := simpleProductInput()
	in.IdempotencyKey = "form-1"
	key := pmsDomain.ProductCreateKey{UserID: "user-a", Key: "form-1"}
	f.keys.made = map[pmsDomain.ProductCreateKey]pmsDomain.ProductMadeWithKey{key: {ProductID: "p-first", Fingerprint: apppms.SimpleProductFingerprint(in)}}

	detail, err := uc.Execute(userCtx("user-a"), in)

	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
	assert.Equal(t, "p-first", detail.Product.ID)
	assert.Equal(t, []string{"p-first"}, f.get.got)
	assert.False(t, f.variants.createCalled, "nothing made again")
	assert.Nil(t, f.skus.created)
	assert.Empty(t, f.outbox.calls, "no event for a repeat")
}

// QA6 (#239): the same key sent with another request (the user renamed
// the product after a lost answer) is refused: the first product is not
// this one, and nothing is made.
func TestCreateSimpleProduct_aKeyReusedForAnotherRequestIsRefused(t *testing.T) {
	db, mock := newOneTxMockDB(t, false)
	uc, f := newSimpleProductUC(db)
	first := simpleProductInput()
	first.IdempotencyKey = "form-1"
	key := pmsDomain.ProductCreateKey{UserID: "user-a", Key: "form-1"}
	f.keys.made = map[pmsDomain.ProductCreateKey]pmsDomain.ProductMadeWithKey{key: {ProductID: "p-first", Fingerprint: apppms.SimpleProductFingerprint(first)}}
	renamed := first
	renamed.Product.Name = "Linen towel, large"

	_, err := uc.Execute(userCtx("user-a"), renamed)

	require.ErrorIs(t, err, pmsDomain.ErrProductCreateKeyReused)
	require.NoError(t, mock.ExpectationsWereMet())
	assert.Empty(t, f.get.got)
	assert.False(t, f.variants.createCalled, "nothing made")
	assert.Empty(t, f.outbox.calls)
}

// QA6 (#239): the fingerprint is what the request asks for, not the key
// it came with nor the caller's input left as given.
func TestSimpleProductFingerprint(t *testing.T) {
	in := simpleProductInput()
	same := simpleProductInput()
	same.IdempotencyKey = "another-key"
	assert.Equal(t, apppms.SimpleProductFingerprint(in), apppms.SimpleProductFingerprint(same))
	explicit := simpleProductInput()
	explicit.SKU.UnitType = pmsDomain.SKUUnitTypeUnit
	assert.Equal(t, apppms.SimpleProductFingerprint(in), apppms.SimpleProductFingerprint(explicit), "as written: defaults filled in")

	for name, change := range map[string]func(*apppms.CreateSimpleProductInput){
		"name":    func(in *apppms.CreateSimpleProductInput) { in.Product.Name = "Other" },
		"sku":     func(in *apppms.CreateSimpleProductInput) { in.SKU.SKUCode = "TOWEL-2" },
		"price":   func(in *apppms.CreateSimpleProductInput) { in.SKU.PriceMinorUnits++ },
		"no sku":  func(in *apppms.CreateSimpleProductInput) { in.SKU = nil },
		"variant": func(in *apppms.CreateSimpleProductInput) { in.VariantName = "Default" },
	} {
		other := simpleProductInput()
		change(&other)
		assert.NotEqual(t, apppms.SimpleProductFingerprint(in), apppms.SimpleProductFingerprint(other), name)
	}
}

// QA6 (#239): keys are each user's own: another user's same key is
// another save.
func TestCreateSimpleProduct_keysAreEachUsersOwn(t *testing.T) {
	db, _ := newOneTxMockDB(t, true)
	uc, f := newSimpleProductUC(db)
	in := simpleProductInput()
	in.IdempotencyKey = "form-1"
	f.keys.made = map[pmsDomain.ProductCreateKey]pmsDomain.ProductMadeWithKey{
		{UserID: "user-a", Key: "form-1"}: {ProductID: "p-first", Fingerprint: apppms.SimpleProductFingerprint(in)},
	}

	detail, err := uc.Execute(userCtx("user-b"), in)

	require.NoError(t, err)
	assert.NotEqual(t, "p-first", detail.Product.ID)
	assert.Empty(t, f.get.got)
	assert.Equal(t, detail.Product.ID, f.keys.remembered(t, pmsDomain.ProductCreateKey{UserID: "user-b", Key: "form-1"}).ProductID)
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
