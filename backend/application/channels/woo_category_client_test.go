package channels_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

// categoryShop is a WooCommerce shop's products and their categories: an
// update with categories replaces the whole list, as WooCommerce does;
// one without leaves it alone.
type categoryShop struct {
	integrationsDomain.WooClient
	products map[string][]string
	requests []integrationsDomain.WooProduct
	gets     int
	getErr   error
}

func newCategoryShop() *categoryShop { return &categoryShop{products: map[string][]string{}} }

func ids(cats []integrationsDomain.WooProductCategory) []string {
	if cats == nil {
		return nil
	}
	out := make([]string, 0, len(cats))
	for _, c := range cats {
		out = append(out, c.ExternalID)
	}
	return out
}

func cats(ids ...string) []integrationsDomain.WooProductCategory {
	out := make([]integrationsDomain.WooProductCategory, 0, len(ids))
	for _, id := range ids {
		out = append(out, integrationsDomain.WooProductCategory{ExternalID: id})
	}
	return out
}

func (s *categoryShop) CreateProduct(_ context.Context, p integrationsDomain.WooProduct) (*integrationsDomain.WooProduct, error) {
	s.requests = append(s.requests, p)
	s.products["700"] = ids(p.Categories)
	return &integrationsDomain.WooProduct{ID: "700", Categories: cats(s.products["700"]...)}, nil
}

func (s *categoryShop) UpdateProduct(_ context.Context, id string, p integrationsDomain.WooProduct) (*integrationsDomain.WooProduct, error) {
	s.requests = append(s.requests, p)
	if p.Categories != nil {
		s.products[id] = ids(p.Categories)
	}
	return &integrationsDomain.WooProduct{ID: id, Categories: cats(s.products[id]...)}, nil
}

func (s *categoryShop) GetProduct(_ context.Context, id string) (*integrationsDomain.WooProduct, error) {
	s.gets++
	if s.getErr != nil {
		return nil, s.getErr
	}
	return &integrationsDomain.WooProduct{ID: id, Categories: cats(s.products[id]...)}, nil
}

func (s *categoryShop) lastRequest() integrationsDomain.WooProduct {
	return s.requests[len(s.requests)-1]
}

// categoryMemory is the category last sent to each Woo product.
type categoryMemory struct {
	sent    map[string]string
	readErr error
}

func newCategoryMemory() *categoryMemory { return &categoryMemory{sent: map[string]string{}} }

func (m *categoryMemory) SentCategory(_ context.Context, conn, externalID string) (string, bool, error) {
	if m.readErr != nil {
		return "", false, m.readErr
	}
	v, ok := m.sent[conn+"|"+externalID]
	return v, ok, nil
}

func (m *categoryMemory) SaveSentCategory(_ context.Context, conn, externalID, categoryID string) error {
	m.sent[conn+"|"+externalID] = categoryID
	return nil
}

func categoryClient(t *testing.T, shop *categoryShop, memory *categoryMemory) integrationsDomain.WooClient {
	t.Helper()
	return appchannels.NewWooCategoryClient(shop, newMockGormDB(t, 8), memory, "conn-1")
}

// A (from CommerceOS), B and C (added in the shop) stay after a change of
// anything else: the update leaves categories out.
func TestWooCategories_anUnchangedCategoryLeavesTheShopsList(t *testing.T) {
	shop, memory := newCategoryShop(), newCategoryMemory()
	shop.products["700"] = []string{"A", "B", "C"}
	memory.sent["conn-1|700"] = "A"

	_, err := categoryClient(t, shop, memory).UpdateProduct(context.Background(), "700",
		integrationsDomain.WooProduct{RegularPrice: "4.99", Categories: cats("A")})

	require.NoError(t, err)
	assert.Nil(t, shop.lastRequest().Categories, "categories left out of the update")
	assert.Equal(t, "4.99", shop.lastRequest().RegularPrice)
	assert.Equal(t, []string{"A", "B", "C"}, shop.products["700"])
	assert.Zero(t, shop.gets)
}

func TestWooCategories_aChangedCategoryReplacesOnlyTheOneSentBefore(t *testing.T) {
	shop, memory := newCategoryShop(), newCategoryMemory()
	shop.products["700"] = []string{"A", "B", "C"}
	memory.sent["conn-1|700"] = "A"

	_, err := categoryClient(t, shop, memory).UpdateProduct(context.Background(), "700",
		integrationsDomain.WooProduct{Categories: cats("D")})

	require.NoError(t, err)
	assert.Equal(t, []string{"B", "C", "D"}, shop.products["700"])
	assert.Equal(t, "D", memory.sent["conn-1|700"])
}

// The first sync after #402 knows nothing of what was sent before: it
// removes nothing, and adds the CommerceOS category when it is missing.
func TestWooCategories_theFirstSyncRemovesNothing(t *testing.T) {
	shop, memory := newCategoryShop(), newCategoryMemory()
	shop.products["700"] = []string{"B", "C"}
	shop.products["701"] = []string{"A", "B"}

	client := categoryClient(t, shop, memory)
	_, err := client.UpdateProduct(context.Background(), "700", integrationsDomain.WooProduct{Categories: cats("A")})
	require.NoError(t, err)
	_, err = client.UpdateProduct(context.Background(), "701", integrationsDomain.WooProduct{Categories: cats("A")})
	require.NoError(t, err)

	assert.Equal(t, []string{"B", "C", "A"}, shop.products["700"])
	assert.Equal(t, []string{"A", "B"}, shop.products["701"])
	assert.Nil(t, shop.lastRequest().Categories, "A already there: nothing to send")
	assert.Equal(t, "A", memory.sent["conn-1|700"])
	assert.Equal(t, "A", memory.sent["conn-1|701"])
}

func TestWooCategories_clearingTheCategoryRemovesOnlyTheOneSent(t *testing.T) {
	shop, memory := newCategoryShop(), newCategoryMemory()
	shop.products["700"] = []string{"A", "B", "C"}
	memory.sent["conn-1|700"] = "A"

	_, err := categoryClient(t, shop, memory).UpdateProduct(context.Background(), "700",
		integrationsDomain.WooProduct{CategoryNone: true})

	require.NoError(t, err)
	assert.Equal(t, []string{"B", "C"}, shop.products["700"])
	assert.Equal(t, "", memory.sent["conn-1|700"])
}

// WooCommerce gives a product without categories its default one, so the
// last category is left rather than sent away; it stays remembered, so a
// later category replaces it.
func TestWooCategories_clearingTheOnlyCategoryLeavesIt(t *testing.T) {
	shop, memory := newCategoryShop(), newCategoryMemory()
	shop.products["700"] = []string{"A"}
	memory.sent["conn-1|700"] = "A"

	client := categoryClient(t, shop, memory)
	_, err := client.UpdateProduct(context.Background(), "700", integrationsDomain.WooProduct{CategoryNone: true})
	require.NoError(t, err)
	assert.Equal(t, []string{"A"}, shop.products["700"])
	assert.Equal(t, "A", memory.sent["conn-1|700"])

	_, err = client.UpdateProduct(context.Background(), "700", integrationsDomain.WooProduct{Categories: cats("D")})
	require.NoError(t, err)
	assert.Equal(t, []string{"D"}, shop.products["700"])
}

func TestWooCategories_noCategoryAndNothingSentLeavesTheShopsList(t *testing.T) {
	shop, memory := newCategoryShop(), newCategoryMemory()
	shop.products["700"] = []string{"B", "C"}

	_, err := categoryClient(t, shop, memory).UpdateProduct(context.Background(), "700",
		integrationsDomain.WooProduct{CategoryNone: true})

	require.NoError(t, err)
	assert.Nil(t, shop.lastRequest().Categories)
	assert.Equal(t, []string{"B", "C"}, shop.products["700"])
	assert.Zero(t, shop.gets)
}

// The resync run twice: the second leaves every product as the first did.
func TestWooCategories_syncingTwiceChangesNothingTheSecondTime(t *testing.T) {
	shop, memory := newCategoryShop(), newCategoryMemory()
	shop.products["700"] = []string{"B", "C"}
	client := categoryClient(t, shop, memory)

	for range 2 {
		_, err := client.UpdateProduct(context.Background(), "700", integrationsDomain.WooProduct{Categories: cats("A")})
		require.NoError(t, err)
	}

	assert.Equal(t, []string{"B", "C", "A"}, shop.products["700"])
	assert.Nil(t, shop.lastRequest().Categories, "the second sync sends no categories")
	assert.Equal(t, 1, shop.gets)
}

func TestWooCategories_creatingAProductSetsItsCategory(t *testing.T) {
	shop, memory := newCategoryShop(), newCategoryMemory()

	out, err := categoryClient(t, shop, memory).CreateProduct(context.Background(),
		integrationsDomain.WooProduct{Categories: cats("A")})

	require.NoError(t, err)
	assert.Equal(t, []string{"A"}, shop.products[out.ID])
	assert.Equal(t, "A", memory.sent["conn-1|"+out.ID])
	assert.Zero(t, shop.gets)
}

// A category that could not be resolved this time (no Woo link yet, or
// the lookup failed) is not "no category": the shop's list is left alone
// and what was sent stays remembered.
func TestWooCategories_anUnknownCategoryLeavesTheShopsList(t *testing.T) {
	shop, memory := newCategoryShop(), newCategoryMemory()
	shop.products["700"] = []string{"A", "B"}
	memory.sent["conn-1|700"] = "A"

	_, err := categoryClient(t, shop, memory).UpdateProduct(context.Background(), "700", integrationsDomain.WooProduct{})

	require.NoError(t, err)
	assert.Nil(t, shop.lastRequest().Categories)
	assert.Equal(t, []string{"A", "B"}, shop.products["700"])
	assert.Equal(t, "A", memory.sent["conn-1|700"])
	assert.Zero(t, shop.gets)
}

// When the shop's list cannot be read, the product is still updated, its
// categories left as they are, and the change is tried at the next sync.
func TestWooCategories_whenTheShopsListCannotBeReadItIsLeftAlone(t *testing.T) {
	shop, memory := newCategoryShop(), newCategoryMemory()
	shop.products["700"] = []string{"A", "B"}
	shop.getErr = errors.New("woo down")
	memory.sent["conn-1|700"] = "A"

	_, err := categoryClient(t, shop, memory).UpdateProduct(context.Background(), "700",
		integrationsDomain.WooProduct{RegularPrice: "3.50", Categories: cats("D")})

	require.NoError(t, err)
	assert.Nil(t, shop.lastRequest().Categories)
	assert.Equal(t, []string{"A", "B"}, shop.products["700"])
	assert.Equal(t, "A", memory.sent["conn-1|700"], "D is tried again at the next sync")
}

func TestWooCategories_whenTheMemoryCannotBeReadNothingIsRemoved(t *testing.T) {
	shop, memory := newCategoryShop(), newCategoryMemory()
	shop.products["700"] = []string{"A", "B"}
	memory.readErr = errors.New("db down")

	_, err := categoryClient(t, shop, memory).UpdateProduct(context.Background(), "700",
		integrationsDomain.WooProduct{Categories: cats("D")})

	require.NoError(t, err)
	assert.Nil(t, shop.lastRequest().Categories)
	assert.Equal(t, []string{"A", "B"}, shop.products["700"])
}
