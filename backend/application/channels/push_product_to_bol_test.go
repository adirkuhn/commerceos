package channels_test

import (
	"context"
	"errors"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	"github.com/adirkuhn/commerceos/domain/errs"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/crypto"
)

// --- Bol-specific fakes (BolClient/BolClientFactory/BolProductOverrideRepository have no other test double in this package yet) ---

type fakeBolClient struct {
	createOfferFn           func(ctx context.Context, in integrationsDomain.BolOfferInput) (string, error)
	updateOfferCalls        []integrationsDomain.BolOfferInput
	contentCalls            []integrationsDomain.BolProductContentInput
	unknownEANErr           error
	getCommissionFn         func(ctx context.Context, ean string, unitPrice float64) (integrationsDomain.BolCommission, error)
	listOrdersFn            func(ctx context.Context, page int, status string) ([]integrationsDomain.BolOrder, error)
	getOrderFn              func(ctx context.Context, orderID string) (*integrationsDomain.BolOrder, error)
	listEconomicOperatorsFn func(ctx context.Context) ([]integrationsDomain.BolEconomicOperator, error)
	findOfferByEANFn        func(ctx context.Context, ean string) (string, bool, error)
	findOfferEANs           []string
	getOfferFn              func(ctx context.Context, offerID string) (integrationsDomain.BolOffer, error)
	getOfferIDs             []string
	listOffersFn            func(ctx context.Context, filter integrationsDomain.BolOfferFilter) ([]integrationsDomain.BolOffer, error)
	listOffersFilters       []integrationsDomain.BolOfferFilter
	setStockCalls           []fakeSetStockCall
	setStockErr             error
	deletedOffers           []string
	deleteErr               error
	notForSaleReasonsFn     func(ctx context.Context, offerID string) ([]integrationsDomain.BolNotForSaleReason, error)
	createShipmentFn        func(ctx context.Context, in integrationsDomain.BolShipmentInput) (integrationsDomain.BolProcessStatus, error)
	createShipmentCalls     []integrationsDomain.BolShipmentInput
	getProcessStatusFn      func(ctx context.Context, id string) (integrationsDomain.BolProcessStatus, error)
	transportIDsFn          func(ctx context.Context, orderID string) ([]string, error)
	updateTransportFn       func(ctx context.Context, transportID string, in integrationsDomain.BolTransportInput) (integrationsDomain.BolProcessStatus, error)
	updateTransportCalls    []fakeUpdateTransportCall
	setOnHoldCalls          []fakeSetOnHoldCall
	setOnHoldErr            error
}

type fakeSetStockCall struct {
	OfferID string
	Amount  int
}

type fakeSetOnHoldCall struct {
	OfferID string
	OnHold  bool
}

func (f *fakeBolClient) CreateOffer(_ context.Context, in integrationsDomain.BolOfferInput) (string, error) {
	return f.createOfferFn(context.Background(), in)
}
func (f *fakeBolClient) UpdateOffer(_ context.Context, _ string, in integrationsDomain.BolOfferInput) error {
	f.updateOfferCalls = append(f.updateOfferCalls, in)
	return nil
}
func (f *fakeBolClient) SetOfferOnHold(_ context.Context, offerID string, onHold bool) error {
	f.setOnHoldCalls = append(f.setOnHoldCalls, fakeSetOnHoldCall{OfferID: offerID, OnHold: onHold})
	return f.setOnHoldErr
}
func (f *fakeBolClient) IsUnknownEAN(err error) bool {
	return f.unknownEANErr != nil && errors.Is(err, f.unknownEANErr)
}
func (f *fakeBolClient) SubmitProductContent(_ context.Context, in integrationsDomain.BolProductContentInput) error {
	f.contentCalls = append(f.contentCalls, in)
	return nil
}
func (f *fakeBolClient) GetCommission(ctx context.Context, ean string, unitPrice float64) (integrationsDomain.BolCommission, error) {
	if f.getCommissionFn != nil {
		return f.getCommissionFn(ctx, ean, unitPrice)
	}
	return integrationsDomain.BolCommission{EAN: ean}, nil
}
func (f *fakeBolClient) ListOrders(ctx context.Context, page int, status string) ([]integrationsDomain.BolOrder, error) {
	if f.listOrdersFn != nil {
		return f.listOrdersFn(ctx, page, status)
	}
	return nil, nil
}
func (f *fakeBolClient) GetOrder(ctx context.Context, orderID string) (*integrationsDomain.BolOrder, error) {
	if f.getOrderFn != nil {
		return f.getOrderFn(ctx, orderID)
	}
	return &integrationsDomain.BolOrder{OrderID: orderID}, nil
}
func (f *fakeBolClient) ListOffers(ctx context.Context, filter integrationsDomain.BolOfferFilter) ([]integrationsDomain.BolOffer, error) {
	f.listOffersFilters = append(f.listOffersFilters, filter)
	if f.listOffersFn != nil {
		return f.listOffersFn(ctx, filter)
	}
	return nil, nil
}
func (f *fakeBolClient) SetOfferStock(_ context.Context, offerID string, amount int) error {
	f.setStockCalls = append(f.setStockCalls, fakeSetStockCall{OfferID: offerID, Amount: amount})
	return f.setStockErr
}
func (f *fakeBolClient) DeleteOffer(_ context.Context, offerID string) error {
	f.deletedOffers = append(f.deletedOffers, offerID)
	return f.deleteErr
}
func (f *fakeBolClient) GetOffer(ctx context.Context, offerID string) (integrationsDomain.BolOffer, error) {
	f.getOfferIDs = append(f.getOfferIDs, offerID)
	if f.getOfferFn != nil {
		return f.getOfferFn(ctx, offerID)
	}
	return integrationsDomain.BolOffer{OfferID: offerID}, nil
}
func (f *fakeBolClient) FindOfferByEAN(ctx context.Context, ean string) (string, bool, error) {
	f.findOfferEANs = append(f.findOfferEANs, ean)
	if f.findOfferByEANFn != nil {
		return f.findOfferByEANFn(ctx, ean)
	}
	return "", false, nil
}
func (f *fakeBolClient) ListEconomicOperators(ctx context.Context) ([]integrationsDomain.BolEconomicOperator, error) {
	if f.listEconomicOperatorsFn != nil {
		return f.listEconomicOperatorsFn(ctx)
	}
	return nil, nil
}
func (f *fakeBolClient) GetNotForSaleReasons(ctx context.Context, offerID string) ([]integrationsDomain.BolNotForSaleReason, error) {
	if f.notForSaleReasonsFn != nil {
		return f.notForSaleReasonsFn(ctx, offerID)
	}
	return nil, nil
}
func (f *fakeBolClient) CreateShipment(ctx context.Context, in integrationsDomain.BolShipmentInput) (integrationsDomain.BolProcessStatus, error) {
	f.createShipmentCalls = append(f.createShipmentCalls, in)
	if f.createShipmentFn != nil {
		return f.createShipmentFn(ctx, in)
	}
	return integrationsDomain.BolProcessStatus{ID: "ps-1", Status: "PENDING"}, nil
}

type fakeUpdateTransportCall struct {
	TransportID string
	Input       integrationsDomain.BolTransportInput
}

func (f *fakeBolClient) ListShipmentTransportIDs(ctx context.Context, orderID string) ([]string, error) {
	if f.transportIDsFn != nil {
		return f.transportIDsFn(ctx, orderID)
	}
	return nil, nil
}
func (f *fakeBolClient) UpdateTransport(ctx context.Context, transportID string, in integrationsDomain.BolTransportInput) (integrationsDomain.BolProcessStatus, error) {
	f.updateTransportCalls = append(f.updateTransportCalls, fakeUpdateTransportCall{TransportID: transportID, Input: in})
	if f.updateTransportFn != nil {
		return f.updateTransportFn(ctx, transportID, in)
	}
	return integrationsDomain.BolProcessStatus{ID: "ps-" + transportID, Status: "PENDING"}, nil
}
func (f *fakeBolClient) GetProcessStatus(ctx context.Context, id string) (integrationsDomain.BolProcessStatus, error) {
	if f.getProcessStatusFn != nil {
		return f.getProcessStatusFn(ctx, id)
	}
	return integrationsDomain.BolProcessStatus{ID: id, Status: "PENDING"}, nil
}

// fakeNotifier is the default notifier newBolUseCase wires in -- tests that
// don't care about notification content get a no-op success; tests that do
// (see TestPushProductToBol_notForSale_*) construct their own.
type fakeNotifier struct {
	calls []appnotifications.CreateNotificationInput
	err   error
}

func (f *fakeNotifier) Execute(_ context.Context, in appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error) {
	f.calls = append(f.calls, in)
	if f.err != nil {
		return nil, f.err
	}
	return &notificationsDomain.Notification{Type: in.Type, Title: in.Title, Message: in.Message, Link: in.Link}, nil
}

type fakeBolClientFactory struct{ client integrationsDomain.BolClient }

func (f *fakeBolClientFactory) NewClient(_, _ string) (integrationsDomain.BolClient, error) {
	return f.client, nil
}

type fakeBolOverrideRepo struct {
	override *channelsDomain.BolProductOverride
	upserted []channelsDomain.BolProductOverride
}

func (f *fakeBolOverrideRepo) FindByProductAndConnection(_ context.Context, _, _ string) (*channelsDomain.BolProductOverride, error) {
	return f.override, nil
}
func (f *fakeBolOverrideRepo) Upsert(_ context.Context, o *channelsDomain.BolProductOverride) error {
	o.ID = "override-1"
	f.upserted = append(f.upserted, *o)
	return nil
}

// fakeBolVariantOverrideRepo holds variant overrides in memory.
type fakeBolVariantOverrideRepo struct {
	overrides []channelsDomain.BolVariantOverride
	deleted   []string
}

func (f *fakeBolVariantOverrideRepo) ListByProductAndConnection(_ context.Context, _, _ string) ([]channelsDomain.BolVariantOverride, error) {
	return f.overrides, nil
}
func (f *fakeBolVariantOverrideRepo) Save(_ context.Context, o *channelsDomain.BolVariantOverride) error {
	o.ID = "variant-override-" + o.VariantID
	for i := range f.overrides {
		if f.overrides[i].VariantID == o.VariantID {
			f.overrides[i] = *o
			return nil
		}
	}
	f.overrides = append(f.overrides, *o)
	return nil
}
func (f *fakeBolVariantOverrideRepo) Delete(_ context.Context, variantID, _ string) error {
	f.deleted = append(f.deleted, variantID)
	kept := f.overrides[:0]
	for _, o := range f.overrides {
		if o.VariantID != variantID {
			kept = append(kept, o)
		}
	}
	f.overrides = kept
	return nil
}

type fakeBolContentRepo struct {
	content  *channelsDomain.BolProductContent
	upserted []channelsDomain.BolProductContent
}

func (f *fakeBolContentRepo) FindByProductAndConnection(_ context.Context, _, _ string) (*channelsDomain.BolProductContent, error) {
	return f.content, nil
}
func (f *fakeBolContentRepo) Upsert(_ context.Context, c *channelsDomain.BolProductContent) error {
	c.ID = "content-1"
	f.upserted = append(f.upserted, *c)
	return nil
}

// fakeSKUByIDRepo backs GetBolCommissionUseCase's narrow skuFinder
// dependency (ISP) -- doesn't implement the full pmsDomain.SKURepository.
type fakeSKUByIDRepo struct {
	skus map[string]pmsDomain.SKU
}

func (f *fakeSKUByIDRepo) FindByID(_ context.Context, id string) (*pmsDomain.SKU, error) {
	sku, ok := f.skus[id]
	if !ok {
		return nil, pmsDomain.ErrSKUNotFound
	}
	return &sku, nil
}

func bolConn() integrationsDomain.Connection {
	encrypted, err := crypto.Encrypt(testEncryptionSecret, "secret")
	if err != nil {
		panic(err)
	}
	return integrationsDomain.Connection{
		ID: "conn-1", Provider: integrationsDomain.ProviderBol,
		ConsumerKey: "client-id", ConsumerSecretEncrypted: encrypted,
		BolEconomicOperatorID: strPtr("op-1"),
	}
}

type pushHarness struct {
	connRepo     *stubConnectionRepo
	productRepo  *stubChannelsProductRepo
	variantRepo  *stubChannelsVariantRepo
	skuRepo      *stubChannelsSKURepo
	listingRepo  *stubListingRepo
	overrideRepo *fakeBolOverrideRepo
	variantOvr   *fakeBolVariantOverrideRepo
	contentRepo  *fakeBolContentRepo
	syncLogRepo  *stubSyncLogRepo
	stockLevel   *stubStockLevelGetter
	vatRates     *fakeVATRates
}

// fakeVATRates answers every tax class with the same rate.
type fakeVATRates struct {
	basisPoints int64
	calls       int
}

func (f *fakeVATRates) RateBasisPoints(_ context.Context, _ *string) (int64, error) {
	f.calls++
	return f.basisPoints, nil
}

func newBolPushHarness(product pmsDomain.Product, variants []pmsDomain.Variant, skusByVariant map[string][]pmsDomain.SKU) *pushHarness {
	conn := bolConn()
	return &pushHarness{
		connRepo:     &stubConnectionRepo{conn: &conn},
		productRepo:  &stubChannelsProductRepo{byID: map[string]pmsDomain.Product{product.ID: product}},
		variantRepo:  &stubChannelsVariantRepo{byProduct: map[string][]pmsDomain.Variant{product.ID: variants}},
		skuRepo:      &stubChannelsSKURepo{byVariant: skusByVariant},
		listingRepo:  &stubListingRepo{listByProduct: map[string][]channelsDomain.ProductChannelListing{}},
		overrideRepo: &fakeBolOverrideRepo{},
		variantOvr:   &fakeBolVariantOverrideRepo{},
		contentRepo:  &fakeBolContentRepo{},
		syncLogRepo:  &stubSyncLogRepo{},
		stockLevel:   &stubStockLevelGetter{},
		vatRates:     &fakeVATRates{},
	}
}

func newBolUseCase(t *testing.T, h *pushHarness, client integrationsDomain.BolClient, mockTxCount int) *appchannels.PushProductToBolUseCase {
	t.Helper()
	return appchannels.NewPushProductToBolUseCase(
		newMockGormDB(t, mockTxCount), h.connRepo, &fakeBolClientFactory{client: client}, testEncryptionSecret,
		h.productRepo, h.variantRepo, h.skuRepo, h.listingRepo, h.overrideRepo, h.variantOvr, h.contentRepo, h.syncLogRepo, h.stockLevel,
		&fakeNotifier{}, &eventrecordtest.Outbox{}, h.vatRates,
	)
}

func newBolUseCaseWithNotifier(t *testing.T, h *pushHarness, client integrationsDomain.BolClient, mockTxCount int, notifier *fakeNotifier) *appchannels.PushProductToBolUseCase {
	t.Helper()
	return appchannels.NewPushProductToBolUseCase(
		newMockGormDB(t, mockTxCount), h.connRepo, &fakeBolClientFactory{client: client}, testEncryptionSecret,
		h.productRepo, h.variantRepo, h.skuRepo, h.listingRepo, h.overrideRepo, h.variantOvr, h.contentRepo, h.syncLogRepo, h.stockLevel,
		notifier, &eventrecordtest.Outbox{}, h.vatRates,
	)
}

// TestPushProductToBol_draftProduct_neverPushed mirrors
// TestPushProductToWoo_draftProduct_neverPushed -- a Draft/Archived product
// must never create an offer on Bol either.
func TestPushProductToBol_draftProduct_neverPushed(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusArchived}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)
	client := &fakeBolClient{createOfferFn: func(_ context.Context, in integrationsDomain.BolOfferInput) (string, error) {
		t.Fatal("must never call CreateOffer for a non-active product")
		return "", nil
	}}

	uc := newBolUseCase(t, h, client, 1)
	result, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.ErrorIs(t, err, channelsDomain.ErrProductNotSyncable)
	require.Empty(t, result)
}

func TestPushProductToBol_createsOfferForSingleSKUProduct(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)

	client := &fakeBolClient{createOfferFn: func(_ context.Context, in integrationsDomain.BolOfferInput) (string, error) {
		assert.Equal(t, "0630509892495", in.EAN)
		assert.Equal(t, "op-1", in.EconomicOperatorID)
		assert.Equal(t, "FBR", in.FulfilmentMethod)
		assert.Equal(t, "NEW", in.ConditionCategory)
		assert.Equal(t, "3-5d", in.DeliveryCode, "falls back to DefaultBolDeliveryCode when the connection hasn't set one")
		assert.Equal(t, []integrationsDomain.BolPrice{{Quantity: 1, UnitPrice: 19.99}}, in.Prices, "no fees, no shipping: the regular price")
		return "offer-1", nil
	}}

	uc := newBolUseCase(t, h, client, 3)
	result, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, result, 1)
	assert.Equal(t, "offer-1", result[0].ExternalID)
	assert.Equal(t, "bol", result[0].Provider)
	assert.Nil(t, result[0].VariantID)
}

func TestPushProductToBol_usesConnectionDeliveryCodeOverDefault(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)
	deliveryCode := "1-2d"
	h.connRepo.conn.BolDeliveryCode = &deliveryCode

	client := &fakeBolClient{createOfferFn: func(_ context.Context, in integrationsDomain.BolOfferInput) (string, error) {
		assert.Equal(t, "1-2d", in.DeliveryCode)
		return "offer-1", nil
	}}

	uc := newBolUseCase(t, h, client, 3)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})
	require.NoError(t, err)
}

func TestPushProductToBol_createsOfferPerVariantForVariableProduct(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: true, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}, {ID: "var-2", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{
		"var-1": {{ID: "sku-1", Barcode: "1111111111116", PriceMinorUnits: 1000}},
		"var-2": {{ID: "sku-2", Barcode: "2222222222222", PriceMinorUnits: 2000}},
	}
	h := newBolPushHarness(product, variants, skus)

	var eansSeen []string
	client := &fakeBolClient{createOfferFn: func(_ context.Context, in integrationsDomain.BolOfferInput) (string, error) {
		eansSeen = append(eansSeen, in.EAN)
		return "offer-" + in.EAN, nil
	}}

	uc := newBolUseCase(t, h, client, 5)
	result, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, result, 2)
	assert.ElementsMatch(t, []string{"1111111111116", "2222222222222"}, eansSeen)
	for _, l := range result {
		assert.NotNil(t, l.VariantID)
	}
}

func TestPushProductToBol_updatesExistingOfferInsteadOfCreating(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-existing", VariantID: nil},
	}

	client := &fakeBolClient{createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
		t.Fatal("must not call CreateOffer when a listing already exists")
		return "", nil
	}}

	uc := newBolUseCase(t, h, client, 3)
	result, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, client.updateOfferCalls, 1)
	require.Len(t, result, 1)
	assert.Equal(t, "offer-existing", result[0].ExternalID)
}

// TestPushProductToBol_updatingExistingOffer_alsoSubmitsProductContent is a
// regression test for a real bug: SubmitProductContent only ever fired on
// the unknown-EAN create-retry path, so a product whose offer already
// exists (the common case -- every push after the first) took the UPDATE
// branch and never submitted product content at all, no matter how many
// fields the merchant saved on the Bol tab's "Product content" section.
// Filling in those fields and clicking Save/Push looked like it worked
// (the offer update succeeded) but Bol's catalog data never changed.
func TestPushProductToBol_updatingExistingOffer_alsoSubmitsProductContent(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-existing", VariantID: nil},
	}
	brand := "Hipoglós"
	h.contentRepo.content = &channelsDomain.BolProductContent{ProductID: "prod-1", ConnectionID: "conn-1", Brand: &brand}

	client := &fakeBolClient{}

	uc := newBolUseCase(t, h, client, 3)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, client.updateOfferCalls, 1)
	require.Len(t, client.contentCalls, 1, "product content must be submitted even when the offer already exists and only needs an update")
	assert.Equal(t, "Hipoglós", client.contentCalls[0].Attributes["Brand"])
}

// TestPushProductToBol_matchesExistingBolOfferByEAN_updatesInsteadOfCreating
// is a regression test for "no link yet between our product and any Bol
// offer": with no local ProductChannelListing row, the old code always
// assumed no Bol offer existed either and blindly POSTed a create -- which
// 409 Conflicts if an offer for this EAN already exists on Bol (created
// before this integration, or orphaned by a lost listing row). Now it
// checks FindOfferByEAN first and links+updates the existing offer.
func TestPushProductToBol_matchesExistingBolOfferByEAN_updatesInsteadOfCreating(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)

	client := &fakeBolClient{
		findOfferByEANFn: func(_ context.Context, ean string) (string, bool, error) {
			assert.Equal(t, "0630509892495", ean)
			return "offer-preexisting", true, nil
		},
		createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
			t.Fatal("must not call CreateOffer when FindOfferByEAN already found a match")
			return "", nil
		},
	}

	uc := newBolUseCase(t, h, client, 3)
	result, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, client.updateOfferCalls, 1)
	require.Len(t, result, 1)
	assert.Equal(t, "offer-preexisting", result[0].ExternalID, "the local listing must link to the matched Bol offer, not a newly created one")
}

func TestPushProductToBol_findOfferByEANFailure_recordsFailedSyncLog(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)

	client := &fakeBolClient{
		findOfferByEANFn: func(_ context.Context, _ string) (string, bool, error) {
			return "", false, errors.New("bol: request failed (500): internal error")
		},
	}

	uc := newBolUseCase(t, h, client, 2)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.Error(t, err)
	require.Len(t, h.syncLogRepo.created, 1)
	assert.Equal(t, channelsDomain.SyncLogStatusError, h.syncLogRepo.created[0].Status)
}

func TestPushProductToBol_onUnknownEAN_submitsProductContentThenRetriesCreate(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)

	unknownEAN := errors.New("unknown ean")
	attempts := 0
	client := &fakeBolClient{unknownEANErr: unknownEAN, createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
		attempts++
		if attempts == 1 {
			return "", unknownEAN
		}
		return "offer-1", nil
	}}

	uc := newBolUseCase(t, h, client, 3)
	result, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	assert.Equal(t, 2, attempts)
	require.Len(t, client.contentCalls, 1)
	assert.Equal(t, "0630509892495", client.contentCalls[0].EAN)
	require.Len(t, result, 1)
	assert.Equal(t, "offer-1", result[0].ExternalID)
}

// TestPushProductToBol_onUnknownEAN_includesProductContentAttributes
// proves BolProductContent fields the merchant filled in under the
// product's Bol tab actually reach SubmitProductContent -- without this,
// the fields exist in the database and the UI but never make it into the
// payload Bol actually receives.
func TestPushProductToBol_onUnknownEAN_includesProductContentAttributes(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)
	brand := "Hipoglós"
	h.contentRepo.content = &channelsDomain.BolProductContent{ProductID: "prod-1", ConnectionID: "conn-1", Brand: &brand}

	unknownEAN := errors.New("unknown ean")
	attempts := 0
	client := &fakeBolClient{unknownEANErr: unknownEAN, createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
		attempts++
		if attempts == 1 {
			return "", unknownEAN
		}
		return "offer-1", nil
	}}

	uc := newBolUseCase(t, h, client, 3)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, client.contentCalls, 1)
	assert.Equal(t, "Hipoglós", client.contentCalls[0].Attributes["Brand"])
}

// TestPushProductToBol_manufacturerFields_useBolsRealAttributeIds is a
// regression test: these three fields used to be keyed by their Dutch UI
// label ("Fabrikant Naam" etc), which Bol's API silently ignores -- no
// error, the POST 202s, the fields just never appear on bol.com. Confirmed
// against Bol's real, published data model
// (productdatamodel.s-bol.com/v10/datamodel_v10_en.json) that the real ids
// are the English strings asserted below.
func TestPushProductToBol_manufacturerFields_useBolsRealAttributeIds(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)
	name, address, contact := "Acme BV", "Main St 1, Amsterdam", "support@acme.example"
	h.contentRepo.content = &channelsDomain.BolProductContent{
		ProductID: "prod-1", ConnectionID: "conn-1",
		ManufacturerName: &name, ManufacturerAddress: &address, ManufacturerContact: &contact,
	}

	unknownEAN := errors.New("unknown ean")
	attempts := 0
	client := &fakeBolClient{unknownEANErr: unknownEAN, createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
		attempts++
		if attempts == 1 {
			return "", unknownEAN
		}
		return "offer-1", nil
	}}

	uc := newBolUseCase(t, h, client, 3)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, client.contentCalls, 1)
	attrs := client.contentCalls[0].Attributes
	assert.Equal(t, "Acme BV", attrs["Manufacturer Name"])
	assert.Equal(t, "Main St 1, Amsterdam", attrs["Manufacturer Address"])
	assert.Equal(t, "support@acme.example", attrs["Manufacturer Email"])
	assert.NotContains(t, attrs, "Fabrikant Naam")
	assert.NotContains(t, attrs, "Fabrikant Adres")
	assert.NotContains(t, attrs, "E-mailadres of online contactformulier van de fabrikant")
}

// TestPushProductToBol_numberAttributes_carryBolsUnitId is a regression
// test for the second class of bug found alongside the wrong-id one: Bol's
// AttributeValue needs value and unitId as sibling fields for number-typed
// attributes, not two separate free-text attributes (which used to be sent
// as "Inhoud"/"Inhoud eenheid" -- both wrong ids AND wrong shape). Content
// amount+unit now merge into one "Capacity" attribute with a translated
// unitId; package width (always millimeters in this domain, no user-typed
// unit to translate) gets a fixed unitId.
func TestPushProductToBol_numberAttributes_carryBolsUnitId(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)
	amount, unit := "250", "ml"
	width := int32(80)
	h.contentRepo.content = &channelsDomain.BolProductContent{
		ProductID: "prod-1", ConnectionID: "conn-1",
		ContentAmount: &amount, ContentUnit: &unit, PackageWidthMM: &width,
	}

	unknownEAN := errors.New("unknown ean")
	attempts := 0
	client := &fakeBolClient{unknownEANErr: unknownEAN, createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
		attempts++
		if attempts == 1 {
			return "", unknownEAN
		}
		return "offer-1", nil
	}}

	uc := newBolUseCase(t, h, client, 3)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, client.contentCalls, 1)
	call := client.contentCalls[0]
	assert.Equal(t, "250", call.Attributes["Capacity"])
	assert.Equal(t, "unece.unit.MLT", call.AttributeUnits["Capacity"])
	assert.Equal(t, "80", call.Attributes["Width"])
	assert.Equal(t, "unece.unit.MMT", call.AttributeUnits["Width"])
	assert.NotContains(t, call.Attributes, "Inhoud")
	assert.NotContains(t, call.Attributes, "Inhoud eenheid")
}

func TestPushProductToBol_missingEAN_returnsError(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)

	client := &fakeBolClient{createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
		t.Fatal("must not call CreateOffer with no EAN")
		return "", nil
	}}

	uc := newBolUseCase(t, h, client, 2)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.Error(t, err)
	assert.ErrorIs(t, err, channelsDomain.ErrBolMissingEAN)
	require.Len(t, h.syncLogRepo.created, 1, "missing EAN must also show up in Sync History")
	assert.Equal(t, channelsDomain.SyncLogStatusError, h.syncLogRepo.created[0].Status)
}

func TestPushProductToBol_usesCustomPriceOverSKUDefaultPrice(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)
	customPrice := int64(2599)
	h.overrideRepo.override = &channelsDomain.BolProductOverride{
		ProductID: "prod-1", ConnectionID: "conn-1", CustomPriceMinorUnits: &customPrice,
	}

	client := &fakeBolClient{createOfferFn: func(_ context.Context, in integrationsDomain.BolOfferInput) (string, error) {
		assert.Equal(t, []integrationsDomain.BolPrice{{Quantity: 1, UnitPrice: 25.99}}, in.Prices)
		return "offer-1", nil
	}}

	uc := newBolUseCase(t, h, client, 3)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})
	require.NoError(t, err)
}

func TestPushProductToBol_recordsSyncLog(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)

	client := &fakeBolClient{createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
		return "offer-1", nil
	}}

	uc := newBolUseCase(t, h, client, 3)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, h.syncLogRepo.created, 1)
	entry := h.syncLogRepo.created[0]
	assert.Equal(t, channelsDomain.SyncFlowPush, entry.Direction)
	assert.Equal(t, channelsDomain.SyncLogStatusSuccess, entry.Status)
	assert.Equal(t, "bol", entry.Provider)
	assert.Equal(t, "19.99", entry.Fields["price"])
}

// TestPushProductToBol_contentOnlyChange_stillWritesASyncLogEntry is a
// regression test for a real prod bug: recordSyncLog's dedup (see its doc
// comment -- a successful sync identical to the last logged entry writes
// no row) diffed only bolOfferToFields (price/stock/ean/etc), never
// product-content attributes. A content-only save (e.g. filling in
// Manufacturer Name, no price/stock change) genuinely reached Bol and
// succeeded, but looked byte-for-byte identical to the previous log entry
// and got silently skipped -- from Sync History's perspective the sync
// never happened (caught 2026-08-25: content fixes deployed and pushed
// with no error, /sync-log showed nothing new).
func TestPushProductToBol_contentOnlyChange_stillWritesASyncLogEntry(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)
	client := &fakeBolClient{createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
		return "offer-1", nil
	}}
	uc := newBolUseCase(t, h, client, 6) // two Execute calls, 3 tenant.WithTenant cycles each

	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})
	require.NoError(t, err)
	require.Len(t, h.syncLogRepo.created, 1, "first push always logs, nothing to diff against yet")

	name := "Acme BV"
	h.contentRepo.content = &channelsDomain.BolProductContent{ProductID: "prod-1", ConnectionID: "conn-1", ManufacturerName: &name}

	_, err = uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})
	require.NoError(t, err)
	require.Len(t, h.syncLogRepo.created, 2, "content-only change (no price/stock movement) must still produce a new Sync History row")
	assert.Equal(t, "Acme BV", h.syncLogRepo.created[1].Fields["Manufacturer Name"])
}

// TestPushProductToBol_createOfferFailure_recordsFailedSyncLog is a
// regression test for a real prod bug: pushOne only ever called
// recordSyncLog on its success paths, so a CreateOffer failure (e.g. Bol's
// real 400 validation error) propagated all the way up as a Go error but
// never left any trace in Sync History -- from the UI's perspective, the
// push simply never happened. This is the failure-path counterpart to
// TestPushProductToBol_recordsSyncLog above.
func TestPushProductToBol_createOfferFailure_recordsFailedSyncLog(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)

	client := &fakeBolClient{createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
		return "", errors.New(`bol: request failed (400): {"violations":[{"name":"condition.name","reason":"required"}]}`)
	}}

	uc := newBolUseCase(t, h, client, 2)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.Error(t, err)
	require.Len(t, h.syncLogRepo.created, 1, "a failed push must still be recorded so it shows up in Sync History")
	entry := h.syncLogRepo.created[0]
	assert.Equal(t, channelsDomain.SyncFlowPush, entry.Direction)
	assert.Equal(t, channelsDomain.SyncLogStatusError, entry.Status)
	assert.Equal(t, "bol", entry.Provider)
	assert.Equal(t, "prod-1", entry.ProductID)
	assert.Equal(t, "conn-1", entry.ConnectionID)
	assert.Contains(t, entry.ErrorMessage, "condition.name")
	assert.Nil(t, entry.ListingID, "no ProductChannelListing was ever created for this failed first push")
}

func TestPushProductToBol_skipsBulkPoolSKU(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", UnitType: pmsDomain.SKUUnitTypeKilo}}}
	h := newBolPushHarness(product, variants, skus)
	client := &fakeBolClient{}

	uc := newBolUseCase(t, h, client, 1)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.Error(t, err)
	assert.ErrorIs(t, err, channelsDomain.ErrCannotPushBulkPoolSKU)
}

func TestPushProductToBol_appliesOverrideEANAndFields(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0000000000000", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)
	h.overrideRepo.override = &channelsDomain.BolProductOverride{
		ProductID: "prod-1", ConnectionID: "conn-1",
		EANOverride: strPtr("9999999999994"), ConditionCategory: "REFURBISHED", FulfilmentMethod: "FBR",
	}

	client := &fakeBolClient{createOfferFn: func(_ context.Context, in integrationsDomain.BolOfferInput) (string, error) {
		assert.Equal(t, "9999999999994", in.EAN)
		assert.Equal(t, "REFURBISHED", in.ConditionCategory)
		return "offer-1", nil
	}}

	uc := newBolUseCase(t, h, client, 3)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})
	require.NoError(t, err)
}

// TestPushProductToBol_nameOverride_winsOverProductNameForBolTitleOnly
// proves the Bol tab's name override reaches Bol's Product Content API
// Title, Bol-only -- pms.Product.Name itself is left untouched (nothing
// else in this codebase reads Title from BolProductOverride), so Woo and
// every other channel keep syncing the real product name.
func TestPushProductToBol_nameOverride_winsOverProductNameForBolTitleOnly(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Real Product Name", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)
	// ReferenceOverride forces contentAttrs non-empty (unconditional
	// "Internal Reference" entry) so SubmitProductContent actually fires --
	// with no content/reference/gpc configured at all, this push would take
	// the CreateOffer-succeeds-immediately path and never call it.
	name, reference := "Custom Bol Title", "ref-1"
	h.overrideRepo.override = &channelsDomain.BolProductOverride{
		ProductID: "prod-1", ConnectionID: "conn-1", NameOverride: &name, ReferenceOverride: &reference,
	}
	client := &fakeBolClient{createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
		return "offer-1", nil
	}}

	uc := newBolUseCase(t, h, client, 3)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, client.contentCalls, 1)
	assert.Equal(t, "Custom Bol Title", client.contentCalls[0].Title)
	assert.Equal(t, "Real Product Name", product.Name, "the product's own name is never mutated by a Bol-only override")
}

// TestPushProductToBol_notForSale_savesNoteAndNotifies is a regression test
// for a real prod symptom: a product's Bol offer stayed "not for sale"
// (Bol's own seller portal message: "mandatory product information is
// missing") with zero error anywhere in this codebase -- every push
// 200/202'd cleanly. Bol only ever reports this via a separate diagnostic
// call (GET .../not-for-sale-reasons), which nothing called before this
// fix. Checked after every successful push to an offer that is not new
// (a new one is checked later, see push_product_to_bol_for_sale_test.go);
// a non-empty result is both
// persisted on the listing (so the Bol tab can show it) and raises a
// notification linking back to the product.
func TestPushProductToBol_notForSale_savesNoteAndNotifies(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{{
		ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-1",
		ExternalEAN: "0630509892495", SyncStatus: channelsDomain.SyncStatusSynced,
	}}
	client := &fakeBolClient{
		createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
			return "offer-1", nil
		},
		notForSaleReasonsFn: func(_ context.Context, offerID string) ([]integrationsDomain.BolNotForSaleReason, error) {
			assert.Equal(t, "offer-1", offerID)
			return []integrationsDomain.BolNotForSaleReason{{
				CountryCode: "NL", Category: "CONTENT", Code: "4004-2",
				Description:       "For this product essential product information is missing",
				MissingAttributes: []string{"Manufacturer Name"},
			}}, nil
		},
	}
	notifier := &fakeNotifier{}

	uc := newBolUseCaseWithNotifier(t, h, client, 3, notifier)
	result, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, result, 1)
	assert.Contains(t, result[0].NotForSaleNote, "essential product information is missing")
	assert.Contains(t, result[0].NotForSaleNote, "Manufacturer Name")

	require.Len(t, notifier.calls, 1)
	assert.Equal(t, notificationsDomain.TypeBolNotForSale, notifier.calls[0].Type)
	assert.Equal(t, "/products/prod-1", notifier.calls[0].Link)
	assert.Contains(t, notifier.calls[0].Params["reason"], "Manufacturer Name")
	assert.Equal(t, "Widget", notifier.calls[0].Params["product"])
}

// TestPushProductToBol_notForSale_doesNotRenotifyOnUnchangedReason proves a
// scheduled resync (which re-pushes on a timer, not just on merchant
// action) doesn't spam a notification every cycle for a problem the
// merchant already knows about -- only a change in the reason re-notifies.
func TestPushProductToBol_notForSale_doesNotRenotifyOnUnchangedReason(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{{
		ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-1",
		ExternalEAN: "0630509892495", SyncStatus: channelsDomain.SyncStatusSynced,
	}}
	client := &fakeBolClient{
		createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
			return "offer-1", nil
		},
		notForSaleReasonsFn: func(context.Context, string) ([]integrationsDomain.BolNotForSaleReason, error) {
			return []integrationsDomain.BolNotForSaleReason{{
				CountryCode: "NL", Category: "CONTENT", Code: "4004-2", Description: "still missing info",
			}}, nil
		},
	}
	notifier := &fakeNotifier{}
	uc := newBolUseCaseWithNotifier(t, h, client, 6, notifier)

	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})
	require.NoError(t, err)
	_, err = uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})
	require.NoError(t, err)

	assert.Len(t, notifier.calls, 1, "same reason on the second push must not fire a second notification")
}

func TestPushProductToBol_sendsUPCABarcodeAsEAN13Everywhere(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "875754010311", PriceMinorUnits: 1199}}}
	h := newBolPushHarness(product, variants, skus)

	var offerEAN string
	client := &fakeBolClient{createOfferFn: func(_ context.Context, in integrationsDomain.BolOfferInput) (string, error) {
		offerEAN = in.EAN
		return "offer-1", nil
	}}

	uc := newBolUseCase(t, h, client, 3)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	assert.Equal(t, "0875754010311", offerEAN)
	assert.Equal(t, []string{"0875754010311"}, client.findOfferEANs)
}

func TestPushProductToBol_invalidEAN_returnsErrorWithoutCallingBol(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "12345", PriceMinorUnits: 1999}}}
	h := newBolPushHarness(product, variants, skus)

	client := &fakeBolClient{createOfferFn: func(_ context.Context, _ integrationsDomain.BolOfferInput) (string, error) {
		t.Fatal("must not call CreateOffer with an invalid EAN")
		return "", nil
	}}

	uc := newBolUseCase(t, h, client, 2)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	assert.ErrorIs(t, err, channelsDomain.ErrBolInvalidEAN)
	require.Len(t, h.syncLogRepo.created, 1, "an invalid EAN must also show up in Sync History")
	assert.Equal(t, channelsDomain.SyncLogStatusError, h.syncLogRepo.created[0].Status)
}

// Regular €25.00 at 9% VAT, €4.95 shipping, Bol fee €0.30 + 15%: each unit
// must leave what the webshop leaves at €25.00.
func bolPricingHarness(t *testing.T) *pushHarness {
	t.Helper()
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", HasVariants: false, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", Barcode: "0630509892495", PriceMinorUnits: 2500}}}
	h := newBolPushHarness(product, variants, skus)
	h.connRepo.conn.BolShippingCostMinorUnits = 495
	h.vatRates.basisPoints = 900
	return h
}

func bolFeeClient(onOffer func(integrationsDomain.BolOfferInput)) *fakeBolClient {
	c := &fakeBolClient{createOfferFn: func(_ context.Context, in integrationsDomain.BolOfferInput) (string, error) {
		onOffer(in)
		return "offer-1", nil
	}}
	c.getCommissionFn = func(_ context.Context, ean string, _ float64) (integrationsDomain.BolCommission, error) {
		return integrationsDomain.BolCommission{EAN: ean, FixedAmount: 0.30, Percentage: 15}, nil
	}
	return c
}

func TestPushProductToBol_withoutCustomPrice_addsBolFeeVATAndShipping(t *testing.T) {
	h := bolPricingHarness(t)
	var offer integrationsDomain.BolOfferInput
	uc := newBolUseCase(t, h, bolFeeClient(func(in integrationsDomain.BolOfferInput) { offer = in }), 3)

	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	assert.Equal(t, []integrationsDomain.BolPrice{{Quantity: 1, UnitPrice: 38.49}}, offer.Prices)
	assert.Equal(t, 1, h.vatRates.calls, "the SKU's VAT code prices the offer")
}

func TestPushProductToBol_bulkPricesEnabled_sendsEveryTier(t *testing.T) {
	h := bolPricingHarness(t)
	h.overrideRepo.override = &channelsDomain.BolProductOverride{
		ProductID: "prod-1", ConnectionID: "conn-1", BundlePricingEnabled: true,
		BundleTiers: []channelsDomain.BolBundleTier{{Quantity: 2}, {Quantity: 4}},
	}
	var offer integrationsDomain.BolOfferInput
	uc := newBolUseCase(t, h, bolFeeClient(func(in integrationsDomain.BolOfferInput) { offer = in }), 3)

	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	assert.Equal(t, []integrationsDomain.BolPrice{
		{Quantity: 1, UnitPrice: 38.49}, {Quantity: 2, UnitPrice: 35.49}, {Quantity: 4, UnitPrice: 33.49},
	}, offer.Prices)
}

func TestPushProductToBol_bulkPricesDisabled_sendsOnlyQuantityOne(t *testing.T) {
	h := bolPricingHarness(t)
	h.overrideRepo.override = &channelsDomain.BolProductOverride{
		ProductID: "prod-1", ConnectionID: "conn-1", BundlePricingEnabled: false,
		BundleTiers: []channelsDomain.BolBundleTier{{Quantity: 2}},
	}
	var offer integrationsDomain.BolOfferInput
	uc := newBolUseCase(t, h, bolFeeClient(func(in integrationsDomain.BolOfferInput) { offer = in }), 3)

	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	assert.Len(t, offer.Prices, 1)
}

func TestPushProductToBol_commissionOverrideIsUsedInsteadOfBolsFee(t *testing.T) {
	h := bolPricingHarness(t)
	bp := int32(1500)
	h.overrideRepo.override = &channelsDomain.BolProductOverride{ProductID: "prod-1", ConnectionID: "conn-1", CommissionOverrideBasisPoints: &bp}
	client := bolFeeClient(func(integrationsDomain.BolOfferInput) {})
	client.getCommissionFn = func(context.Context, string, float64) (integrationsDomain.BolCommission, error) {
		t.Fatal("the merchant's own commission replaces the live lookup")
		return integrationsDomain.BolCommission{}, nil
	}
	uc := newBolUseCase(t, h, client, 3)

	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})
	require.NoError(t, err)
}

func TestPushProductToBol_invalidBulkPrices_failWithoutCallingBolAndShowInSyncHistory(t *testing.T) {
	h := bolPricingHarness(t)
	custom, tier := int64(3000), int64(3000)
	h.overrideRepo.override = &channelsDomain.BolProductOverride{
		ProductID: "prod-1", ConnectionID: "conn-1", CustomPriceMinorUnits: &custom, BundlePricingEnabled: true,
		BundleTiers: []channelsDomain.BolBundleTier{{Quantity: 2, UnitPriceMinorUnits: &tier}},
	}
	client := bolFeeClient(func(integrationsDomain.BolOfferInput) { t.Fatal("must not send prices Bol would reject") })
	uc := newBolUseCase(t, h, client, 2)

	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	assert.ErrorIs(t, err, channelsDomain.ErrBolBundlePriceStep)
	require.Len(t, h.syncLogRepo.created, 1)
	assert.Equal(t, channelsDomain.SyncLogStatusError, h.syncLogRepo.created[0].Status)
}

func TestPushProductToBol_commissionLookupFailure_failsThePush(t *testing.T) {
	h := bolPricingHarness(t)
	client := bolFeeClient(func(integrationsDomain.BolOfferInput) { t.Fatal("no offer without a price") })
	client.getCommissionFn = func(context.Context, string, float64) (integrationsDomain.BolCommission, error) {
		return integrationsDomain.BolCommission{}, errors.New("bol down")
	}
	uc := newBolUseCase(t, h, client, 2)

	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	assert.ErrorIs(t, err, channelsDomain.ErrBolCommissionRequestFailed)
}

func twoBolVariants(barcode1, barcode2 string) (pmsDomain.Product, []pmsDomain.Variant, map[string][]pmsDomain.SKU) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Carne Seca", HasVariants: true, Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1", Name: "250 g"}, {ID: "var-2", ProductID: "prod-1", Name: "500 g"}}
	skus := map[string][]pmsDomain.SKU{
		"var-1": {{ID: "sku-1", SKUCode: "CARNE-250", Barcode: barcode1, PriceMinorUnits: 1000}},
		"var-2": {{ID: "sku-2", SKUCode: "CARNE-500", Barcode: barcode2, PriceMinorUnits: 2000}},
	}
	return product, variants, skus
}

func offerRecorder(seen *[]integrationsDomain.BolOfferInput) *fakeBolClient {
	return &fakeBolClient{createOfferFn: func(_ context.Context, in integrationsDomain.BolOfferInput) (string, error) {
		*seen = append(*seen, in)
		return "offer-" + in.EAN, nil
	}}
}

// The bug: a product-level EAN override sent every variant to Bol under
// that one EAN, so Bol saw one product. With variants it is ignored; each
// variant goes under its own override or barcode.
func TestPushProductToBol_variantsNeverShareTheProductEANOverride(t *testing.T) {
	product, variants, skus := twoBolVariants("1111111111116", "")
	h := newBolPushHarness(product, variants, skus)
	h.overrideRepo.override = &channelsDomain.BolProductOverride{EANOverride: strPtr("8712345678906"), ReferenceOverride: strPtr("REF")}
	h.variantOvr.overrides = []channelsDomain.BolVariantOverride{
		{VariantID: "var-2", EANOverride: strPtr("4006381333931"), NameOverride: strPtr("Carne Seca 500 g"), ReferenceOverride: strPtr("REF-500")},
	}
	var seen []integrationsDomain.BolOfferInput

	uc := newBolUseCase(t, h, offerRecorder(&seen), 5)
	result, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, result, 2)
	byEAN := map[string]string{}
	for _, o := range seen {
		byEAN[o.EAN] = o.Reference
	}
	assert.Equal(t, map[string]string{"1111111111116": "REF", "4006381333931": "REF-500"}, byEAN,
		"the barcode and the variant's own EAN; the reference follows the product unless the variant has its own")
}

// One variant that cannot go up no longer stops the others; the error
// names the variant that failed.
func TestPushProductToBol_oneFailingVariantDoesNotStopTheOthers(t *testing.T) {
	product, variants, skus := twoBolVariants("", "2222222222222")
	h := newBolPushHarness(product, variants, skus)
	var seen []integrationsDomain.BolOfferInput

	uc := newBolUseCase(t, h, offerRecorder(&seen), 6)
	result, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.ErrorIs(t, err, channelsDomain.ErrBolVariantsFailed)
	detail, _ := errs.DetailOf(err)
	assert.Contains(t, detail, "CARNE-250")
	assert.NotContains(t, detail, "CARNE-500")
	require.Len(t, result, 1, "the variant with an EAN still went up")
	require.Len(t, seen, 1)
	assert.Equal(t, "2222222222222", seen[0].EAN)
	require.NotEmpty(t, h.syncLogRepo.created)
	assert.Equal(t, "CARNE-250", h.syncLogRepo.created[0].Fields["sku"], "Sync History says which variant failed")
}

// Two variants under one EAN would be one offer on Bol: the second is
// refused, the first goes up.
func TestPushProductToBol_refusesASecondVariantUnderTheSameEAN(t *testing.T) {
	product, variants, skus := twoBolVariants("1111111111116", "2222222222222")
	h := newBolPushHarness(product, variants, skus)
	h.variantOvr.overrides = []channelsDomain.BolVariantOverride{{VariantID: "var-2", EANOverride: strPtr("1111111111116")}}
	var seen []integrationsDomain.BolOfferInput

	uc := newBolUseCase(t, h, offerRecorder(&seen), 6)
	result, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.ErrorIs(t, err, channelsDomain.ErrBolVariantsFailed)
	detail, _ := errs.DetailOf(err)
	assert.Contains(t, detail, "CARNE-500")
	require.Len(t, result, 1)
	require.Len(t, seen, 1)
}

// A product without variants keeps returning its own error.
func TestPushProductToBol_singleProductKeepsItsOwnError(t *testing.T) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Carne Seca", Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", SKUCode: "CARNE-250", PriceMinorUnits: 1000}}}
	h := newBolPushHarness(product, variants, skus)

	uc := newBolUseCase(t, h, &fakeBolClient{}, 3)
	_, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.ErrorIs(t, err, channelsDomain.ErrBolMissingEAN)
	assert.NotErrorIs(t, err, channelsDomain.ErrBolVariantsFailed)
}
