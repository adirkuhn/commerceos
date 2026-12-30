package channels_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

// wooShop is a WooCommerce shop's products and media library: an image
// sent by src becomes a new file with a new id; an id it does not have
// is refused, as WooCommerce does.
type wooShop struct {
	integrationsDomain.WooClient
	files    map[int]string // image id -> src
	products map[string][]integrationsDomain.WooProductImage
	requests []integrationsDomain.WooProduct
	gets     int
	nextID   int
}

func newWooShop() *wooShop {
	return &wooShop{files: map[int]string{}, products: map[string][]integrationsDomain.WooProductImage{}, nextID: 100}
}

func (s *wooShop) store(p integrationsDomain.WooProduct) ([]integrationsDomain.WooProductImage, error) {
	p.Images = append([]integrationsDomain.WooProductImage(nil), p.Images...) // as sent
	s.requests = append(s.requests, p)
	out := make([]integrationsDomain.WooProductImage, 0, len(p.Images))
	for _, img := range p.Images {
		if img.ID != 0 {
			src, ok := s.files[img.ID]
			if !ok {
				return nil, &integrationsDomain.WooInvalidImageError{ImageID: img.ID, Message: fmt.Sprintf("#%d is an invalid image ID.", img.ID)}
			}
			out = append(out, integrationsDomain.WooProductImage{ID: img.ID, URL: src, Alt: img.Alt})
			continue
		}
		s.nextID++
		name := strings.TrimSuffix(img.URL[strings.LastIndex(img.URL, "/")+1:], ".webp")
		src := fmt.Sprintf("https://shop.example/wp-content/uploads/%s-%d.webp", name, s.nextID)
		s.files[s.nextID] = src
		out = append(out, integrationsDomain.WooProductImage{ID: s.nextID, URL: src, Alt: img.Alt})
	}
	return out, nil
}

func (s *wooShop) CreateProduct(_ context.Context, p integrationsDomain.WooProduct) (*integrationsDomain.WooProduct, error) {
	images, err := s.store(p)
	if err != nil {
		return nil, err
	}
	id := strconv.Itoa(len(s.products) + 700)
	s.products[id] = images
	return &integrationsDomain.WooProduct{ID: id, Images: images}, nil
}

func (s *wooShop) UpdateProduct(_ context.Context, id string, p integrationsDomain.WooProduct) (*integrationsDomain.WooProduct, error) {
	images, err := s.store(p)
	if err != nil {
		return nil, err
	}
	if len(p.Images) > 0 || p.ClearImages {
		s.products[id] = images
	}
	return &integrationsDomain.WooProduct{ID: id, Images: s.products[id]}, nil
}

func (s *wooShop) GetProduct(_ context.Context, id string) (*integrationsDomain.WooProduct, error) {
	s.gets++
	return &integrationsDomain.WooProduct{ID: id, Images: s.products[id]}, nil
}

func (s *wooShop) uploads() int {
	n := 0
	for _, r := range s.requests {
		for _, img := range r.Images {
			if img.ID == 0 {
				n++
			}
		}
	}
	return n
}

// imageMemory is the stored image ids and sent fingerprints.
type imageMemory struct {
	ids  map[string]int // connection|media -> id
	sent map[string]string
}

func newImageMemory() *imageMemory {
	return &imageMemory{ids: map[string]int{}, sent: map[string]string{}}
}

func (m *imageMemory) ImageIDs(_ context.Context, conn string, media []string) (map[string]int, error) {
	out := map[string]int{}
	for _, id := range media {
		if v, ok := m.ids[conn+"|"+id]; ok {
			out[id] = v
		}
	}
	return out, nil
}
func (m *imageMemory) SaveImageIDs(_ context.Context, conn string, ids map[string]int) error {
	for media, id := range ids {
		m.ids[conn+"|"+media] = id
	}
	return nil
}
func (m *imageMemory) ForgetImageIDs(_ context.Context, conn string, media []string) error {
	for _, id := range media {
		delete(m.ids, conn+"|"+id)
	}
	return nil
}
func (m *imageMemory) SentImages(_ context.Context, conn, external string) (string, bool, error) {
	v, ok := m.sent[conn+"|"+external]
	return v, ok, nil
}
func (m *imageMemory) SaveSentImages(_ context.Context, conn, external, fingerprint string) error {
	m.sent[conn+"|"+external] = fingerprint
	return nil
}

func img(media string) integrationsDomain.WooProductImage {
	return integrationsDomain.WooProductImage{MediaID: media, URL: "https://cdn.example/t/" + media + ".webp", Alt: "Pão"}
}

func product(images ...integrationsDomain.WooProductImage) integrationsDomain.WooProduct {
	return integrationsDomain.WooProduct{Name: "Pão de queijo", Images: images}
}

func imageClient(t *testing.T, shop *wooShop, memory *imageMemory, conn string) integrationsDomain.WooClient {
	return appchannels.NewWooImageClient(shop, newMockGormDB(t, 40), memory, conn)
}

func TestWooImages_aSecondSyncWithoutChangesSendsNoImages(t *testing.T) {
	ctx := context.Background()
	shop, memory := newWooShop(), newImageMemory()
	c := imageClient(t, shop, memory, "conn-1")
	created, err := c.CreateProduct(ctx, product(img("m-1"), img("m-2")))
	require.NoError(t, err)

	_, err = c.UpdateProduct(ctx, created.ID, product(img("m-1"), img("m-2")))
	require.NoError(t, err)
	p := product(img("m-1"), img("m-2"))
	p.Name = "Pão de queijo (novo preço)"
	_, err = c.UpdateProduct(ctx, created.ID, p)
	require.NoError(t, err)

	require.Len(t, shop.requests, 3)
	assert.Nil(t, shop.requests[1].Images, "unchanged: no images in the request")
	assert.Nil(t, shop.requests[2].Images, "only the text changed")
	assert.Len(t, shop.products[created.ID], 2, "the shop keeps them")
}

func TestWooImages_aChangedOrderOrAltSendsIDsOnly(t *testing.T) {
	ctx := context.Background()
	shop, memory := newWooShop(), newImageMemory()
	c := imageClient(t, shop, memory, "conn-1")
	created, err := c.CreateProduct(ctx, product(img("m-1"), img("m-2")))
	require.NoError(t, err)

	renamed := img("m-1")
	renamed.Alt = "Pão de queijo"
	_, err = c.UpdateProduct(ctx, created.ID, product(img("m-2"), renamed))

	require.NoError(t, err)
	last := shop.requests[1]
	require.Len(t, last.Images, 2)
	assert.Equal(t, []int{102, 101}, []int{last.Images[0].ID, last.Images[1].ID})
	assert.Equal(t, "Pão de queijo", last.Images[1].Alt)
	assert.Equal(t, 2, shop.uploads(), "nothing uploaded again")
}

func TestWooImages_anAddedImageIsTheOnlyUpload(t *testing.T) {
	ctx := context.Background()
	shop, memory := newWooShop(), newImageMemory()
	c := imageClient(t, shop, memory, "conn-1")
	created, err := c.CreateProduct(ctx, product(img("m-1")))
	require.NoError(t, err)

	_, err = c.UpdateProduct(ctx, created.ID, product(img("m-1"), img("m-2")))

	require.NoError(t, err)
	last := shop.requests[1]
	assert.Equal(t, 101, last.Images[0].ID)
	assert.Zero(t, last.Images[1].ID)
	assert.Equal(t, 2, shop.uploads())
}

func TestWooImages_oneImageSharedByThreeProductsIsUploadedOnce(t *testing.T) {
	ctx := context.Background()
	shop, memory := newWooShop(), newImageMemory()
	c := imageClient(t, shop, memory, "conn-1")

	for range 3 {
		_, err := c.CreateProduct(ctx, product(img("m-1")))
		require.NoError(t, err)
	}

	assert.Equal(t, 1, shop.uploads())
	assert.Len(t, shop.files, 1)
}

// A product already in the shop from before: its images are taken over
// by file name, nothing is uploaded.
func TestWooImages_anExistingProductsImagesAreAdoptedByFileName(t *testing.T) {
	ctx := context.Background()
	shop, memory := newWooShop(), newImageMemory()
	shop.files[55] = "https://shop.example/wp-content/uploads/2026/11/m-1-3.webp"
	shop.files[56] = "https://shop.example/wp-content/uploads/2026/11/m-2.webp"
	shop.products["700"] = []integrationsDomain.WooProductImage{{ID: 55, URL: shop.files[55]}, {ID: 56, URL: shop.files[56]}}
	c := imageClient(t, shop, memory, "conn-1")

	_, err := c.UpdateProduct(ctx, "700", product(img("m-2"), img("m-1")))

	require.NoError(t, err)
	assert.Zero(t, shop.uploads())
	assert.Equal(t, []int{56, 55}, []int{shop.requests[0].Images[0].ID, shop.requests[0].Images[1].ID})
	assert.Equal(t, 1, shop.gets)
}

// An image deleted in WordPress: the shop refuses its id, so it is sent
// once by file and the new id kept -- no retrying the same.
func TestWooImages_aDeletedImageIsUploadedOnceAgain(t *testing.T) {
	ctx := context.Background()
	shop, memory := newWooShop(), newImageMemory()
	c := imageClient(t, shop, memory, "conn-1")
	created, err := c.CreateProduct(ctx, product(img("m-1"), img("m-2")))
	require.NoError(t, err)
	delete(shop.files, 101)

	_, err = c.UpdateProduct(ctx, created.ID, product(img("m-2"), img("m-1")))
	require.NoError(t, err)
	_, err = c.UpdateProduct(ctx, created.ID, product(img("m-1"), img("m-2")))
	require.NoError(t, err)

	require.Len(t, shop.requests, 4, "create, refused, once more by file, then by ids")
	assert.Equal(t, 3, shop.uploads(), "m-1 once more, m-2 not")
	last := shop.requests[len(shop.requests)-1]
	assert.NotZero(t, last.Images[0].ID)
	assert.Equal(t, 102, last.Images[1].ID)
}

func TestWooImages_removingAllImagesRemovesThemInTheShop(t *testing.T) {
	ctx := context.Background()
	shop, memory := newWooShop(), newImageMemory()
	c := imageClient(t, shop, memory, "conn-1")
	created, err := c.CreateProduct(ctx, product(img("m-1")))
	require.NoError(t, err)

	_, err = c.UpdateProduct(ctx, created.ID, product())

	require.NoError(t, err)
	assert.True(t, shop.requests[1].ClearImages)
	assert.Empty(t, shop.products[created.ID])
}

// A product whose images were never sent from here keeps the shop's when
// it has none here (e.g. linked to an existing Woo product).
func TestWooImages_noImagesHereNeverClearsAProductNotSentFromHere(t *testing.T) {
	ctx := context.Background()
	shop, memory := newWooShop(), newImageMemory()
	shop.files[55] = "https://shop.example/a.webp"
	shop.products["700"] = []integrationsDomain.WooProductImage{{ID: 55, URL: shop.files[55]}}
	c := imageClient(t, shop, memory, "conn-1")

	_, err := c.UpdateProduct(ctx, "700", product())

	require.NoError(t, err)
	assert.False(t, shop.requests[0].ClearImages)
	assert.Len(t, shop.products["700"], 1)
}

func TestWooImages_twoConnectionsNeverShareIDs(t *testing.T) {
	ctx := context.Background()
	memory := newImageMemory()
	one, two := newWooShop(), newWooShop()
	_, err := imageClient(t, one, memory, "conn-1").CreateProduct(ctx, product(img("m-1")))
	require.NoError(t, err)

	_, err = imageClient(t, two, memory, "conn-2").CreateProduct(ctx, product(img("m-1")))

	require.NoError(t, err)
	assert.Equal(t, 1, two.uploads(), "the second shop gets the file")
}

// #389 end to end: a product synced twice without a change to its images
// sends them the first time only.
func TestSyncProductToChannels_sendsImagesOnlyWhenTheyChanged(t *testing.T) {
	product, variant, sku := simplePhysicalProduct()
	listing := channelsDomain.ProductChannelListing{
		ID: "listing-1", ProductID: product.ID, ConnectionID: "conn-1",
		Provider: string(integrationsDomain.ProviderWooCommerce), ExternalID: "555",
		SyncStatus: channelsDomain.SyncStatusSynced,
	}
	h := newSyncHarness(product, variant, sku, []channelsDomain.ProductChannelListing{listing})
	h.mediaRepo.byProduct = map[string][]pmsDomain.Media{
		product.ID: {{ID: "media-1", ProductID: &product.ID, URL: "https://cdn.example.com/front.jpg", AltText: "Front"}},
	}
	memory := newImageMemory()

	require.NoError(t, h.newSyncUseCase(t, 40).WithWooImages(memory).Execute(context.Background(), product.ID))
	require.NoError(t, h.newSyncUseCase(t, 40).WithWooImages(memory).Execute(context.Background(), product.ID))

	require.Len(t, h.wooClient.updateProductCalled, 2)
	assert.Len(t, h.wooClient.updateProductCalled[0].Product.Images, 1)
	assert.Nil(t, h.wooClient.updateProductCalled[1].Product.Images, "unchanged")
}
