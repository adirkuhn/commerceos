package storefront_test

import (
	"context"
	"github.com/adirkuhn/commerceos/domain/vat"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	appstorefront "github.com/adirkuhn/commerceos/application/storefront"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	couponsDomain "github.com/adirkuhn/commerceos/domain/coupons"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	fxDomain "github.com/adirkuhn/commerceos/domain/fx"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/locale"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	storefrontDomain "github.com/adirkuhn/commerceos/domain/storefront"
)

// fakeSalesOrderCreator captures the CreateSalesOrderInput it was called
// with -- checkout's own logic (tax math, line mapping) is what these
// tests actually verify.
type fakeSalesOrderCreator struct {
	got appoms.CreateSalesOrderInput
	err error
}

func (f *fakeSalesOrderCreator) Execute(_ context.Context, in appoms.CreateSalesOrderInput) (*appoms.CreateSalesOrderResult, error) {
	f.got = in
	if f.err != nil {
		return nil, f.err
	}
	return &appoms.CreateSalesOrderResult{SalesOrder: omsDomain.SalesOrder{ID: "order-1", Number: in.Number}}, nil
}

type fakeCustomerCreator struct {
	out *customersDomain.Customer
	err error
}

func (f *fakeCustomerCreator) Execute(_ context.Context, in appcustomers.CreateCustomerInput) (*customersDomain.Customer, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.out != nil {
		return f.out, nil
	}
	return &customersDomain.Customer{ID: "new-customer-1", Email: in.Email}, nil
}

type fakePaymentLinkGenerator struct {
	link           *integrationsDomain.PaymentLink
	ok             bool
	err            error
	gotDescription string
}

// Execute is nil-receiver-safe -- passing a nil *fakePaymentLinkGenerator
// through the exported paymentLinkGenerator interface parameter (as tests
// exercising "channel has no payment method wired at all" do) would
// otherwise wrap a non-nil interface around a nil pointer, the classic
// typed-nil trap, rather than behave like a real "not configured" case.
func (f *fakePaymentLinkGenerator) Execute(_ context.Context, _ string, _ int64, _, description, _ string) (*integrationsDomain.PaymentLink, bool, error) {
	if f == nil {
		return nil, false, nil
	}
	f.gotDescription = description
	return f.link, f.ok, f.err
}

func validCheckoutInput() appstorefront.CheckoutInput {
	addr := appstorefront.CheckoutAddressInput{FirstName: "A", LastName: "B", Address1: "Street 1", City: "Amsterdam", Postcode: "1000AA", Country: "NL"}
	return appstorefront.CheckoutInput{Email: "shopper@example.com", Billing: addr, Shipping: addr}
}

// fakeConnectionRepo/fakeShippingSettingsRepo/fakeDeliveryPriceEstimator
// back CheckoutCartUseCase's optional shipping-estimate dependencies --
// newCheckoutUseCase passes nil for all three (estimateShipping's nil
// check short-circuits before ever touching them), so only the shipping-
// specific tests below construct the use case with real fakes here.
type fakeConnectionRepo struct {
	byTenant []integrationsDomain.Connection
	err      error
}

func (f *fakeConnectionRepo) Create(context.Context, *integrationsDomain.Connection) error {
	return nil
}
func (f *fakeConnectionRepo) FindByID(context.Context, string) (*integrationsDomain.Connection, error) {
	return nil, nil
}
func (f *fakeConnectionRepo) ListByTenant(context.Context) ([]integrationsDomain.Connection, error) {
	return f.byTenant, f.err
}
func (f *fakeConnectionRepo) Update(context.Context, *integrationsDomain.Connection) error {
	return nil
}
func (f *fakeConnectionRepo) FindByStore(context.Context, integrationsDomain.Provider, integrationsDomain.StoreURL) (*integrationsDomain.Connection, error) {
	return nil, integrationsDomain.ErrConnectionNotFound
}

type fakeShippingSettingsRepo struct {
	out *shippingDomain.ShippingConnectionSettings
	err error
}

func (f *fakeShippingSettingsRepo) FindByConnectionID(context.Context, string) (*shippingDomain.ShippingConnectionSettings, error) {
	return f.out, f.err
}
func (f *fakeShippingSettingsRepo) Upsert(context.Context, *shippingDomain.ShippingConnectionSettings) error {
	return nil
}

type fakeDeliveryPriceEstimator struct {
	out []shippingDomain.DeliveryPriceOption
	err error

	gotInput appshipping.GetDeliveryPriceEstimateInput
}

func (f *fakeDeliveryPriceEstimator) Execute(_ context.Context, in appshipping.GetDeliveryPriceEstimateInput) ([]shippingDomain.DeliveryPriceOption, error) {
	f.gotInput = in
	return f.out, f.err
}

// checkoutChannelRepo backs every checkout test's resolveWarehouse call --
// both channel IDs used across this file's fixtures (openCartWithOneItem's
// "channel-1" and the fx coupon test's "channel-usd") already have a
// DefaultWarehouseID configured, so the happy-path tests below never need
// to think about it.
func checkoutChannelRepo() *fakeChannelRepo {
	return &fakeChannelRepo{byID: map[string]channelsDomain.SalesChannel{
		"channel-1":   internalChannelWithWarehouse("channel-1", "wh-1"),
		"channel-usd": internalChannelWithWarehouse("channel-usd", "wh-1"),
	}}
}

func newCheckoutUseCase(t *testing.T, n int, cartRepo *fakeCartRepo, customerRepo *fakeCustomerRepo, createCustomer *fakeCustomerCreator, createOrder *fakeSalesOrderCreator, vatCodes *fakeVATCodes, outboxRepo *fakeOutboxRepo, paymentGen *fakePaymentLinkGenerator) *appstorefront.CheckoutCartUseCase {
	return appstorefront.NewCheckoutCartUseCase(
		newMockGormDB(t, n), cartRepo, checkoutChannelRepo(), customerRepo, createCustomer, createOrder, vatCodes, outboxRepo, paymentGen,
		nil, nil, nil, nil,
		&fakeCouponCurrencyAmountRepo{}, &fakeExchangeRateRepo{}, nil,
	)
}

func openCartWithOneItem() storefrontDomain.Cart {
	return storefrontDomain.Cart{
		ID: "cart-1", SalesChannelID: "channel-1", Token: "token-1",
		Items: []storefrontDomain.CartItem{{SKUID: "sku-1", SKUCode: "SKU-A", ProductName: "Widget", Quantity: 2, PriceMinorUnits: 500, CurrencyCode: "EUR"}},
	}
}

// 5 transactions: loadOpenCart, resolveWarehouse, resolveCustomer's
// FindByEmail read, loadTaxConfig, markCheckedOutAndPublish -- see
// CheckoutCartUseCase's doc comment on why customer-creation and
// order-creation (both fakes here) never count towards this.
const checkoutTxnCount = 5

func TestCheckoutCart_placesAPendingOrderForAnExistingCustomer(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	createOrder := &fakeSalesOrderCreator{}
	outboxRepo := &fakeOutboxRepo{}
	uc := newCheckoutUseCase(t, checkoutTxnCount, cartRepo, customerRepo, &fakeCustomerCreator{}, createOrder, &fakeVATCodes{}, outboxRepo, nil)

	result, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.NoError(t, err)
	require.Equal(t, "sku-1", createOrder.got.LineItems[0].SKUID)
	require.NotNil(t, createOrder.got.SalesChannelID)
	require.Equal(t, "channel-1", *createOrder.got.SalesChannelID)
	require.Equal(t, omsDomain.SalesOrderSourceInternal, createOrder.got.Source)
	require.Equal(t, omsDomain.SalesOrderStatusPending, createOrder.got.Status)
	require.Equal(t, "existing-customer-1", *createOrder.got.CustomerID)
	require.Equal(t, int64(1000), createOrder.got.TotalMinorUnits)
	require.NotNil(t, cartRepo.updated)
	require.NotNil(t, cartRepo.updated.CheckedOutAt)
	require.Contains(t, outboxRepo.subjects, "storefront.order.placed")
	require.Equal(t, "EUR", result.CurrencyCode)
	require.Nil(t, result.PaymentURL)
}

// The language the shopper checked out in is kept on the order.
func TestCheckoutCart_keepsTheShoppersLanguageOnTheOrder(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	createOrder := &fakeSalesOrderCreator{}
	uc := newCheckoutUseCase(t, checkoutTxnCount, cartRepo, customerRepo, &fakeCustomerCreator{}, createOrder, &fakeVATCodes{}, &fakeOutboxRepo{}, nil)
	in := validCheckoutInput()
	in.Language = locale.Dutch

	_, err := uc.Execute(context.Background(), "token-1", in)

	require.NoError(t, err)
	require.Equal(t, locale.Dutch, createOrder.got.Language)
}

func TestCheckoutCart_EstimateTotal(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	uc := newCheckoutUseCase(t, checkoutTxnCount, cartRepo, &fakeCustomerRepo{}, &fakeCustomerCreator{}, &fakeSalesOrderCreator{}, &fakeVATCodes{}, &fakeOutboxRepo{}, nil)

	estimate, err := uc.EstimateTotal(context.Background(), "token-1", validCheckoutInput().Shipping, "")

	require.NoError(t, err)
	require.Equal(t, int64(1000), estimate.SubtotalMinorUnits)
	require.Equal(t, int64(1000), estimate.TotalMinorUnits)
	require.Equal(t, "EUR", estimate.CurrencyCode)
	require.Zero(t, estimate.DiscountMinorUnits)
	// Never creates an order or touches the cart -- it's a quote, used by
	// CreatePaymentIntentUseCase to know the amount to start a Stripe
	// PaymentIntent for before checkout actually happens.
	require.Nil(t, cartRepo.updated)
}

func TestCheckoutCart_EstimateTotal_propagatesCartNotFound(t *testing.T) {
	uc := newCheckoutUseCase(t, checkoutTxnCount, &fakeCartRepo{}, &fakeCustomerRepo{}, &fakeCustomerCreator{}, &fakeSalesOrderCreator{}, &fakeVATCodes{}, &fakeOutboxRepo{}, nil)

	_, err := uc.EstimateTotal(context.Background(), "missing-token", validCheckoutInput().Shipping, "")

	require.ErrorIs(t, err, storefrontDomain.ErrCartNotFound)
}

func TestCheckoutCart_createsAGuestCustomerWhenEmailIsNew(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	createOrder := &fakeSalesOrderCreator{}
	uc := newCheckoutUseCase(t, checkoutTxnCount, cartRepo, &fakeCustomerRepo{}, &fakeCustomerCreator{}, createOrder, &fakeVATCodes{}, &fakeOutboxRepo{}, nil)

	_, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.NoError(t, err)
	require.Equal(t, "new-customer-1", *createOrder.got.CustomerID)
}

func TestCheckoutCart_appliesTaxRateForShippingCountryOnTopOfExclusivePrice(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	createOrder := &fakeSalesOrderCreator{}
	vatCodes := &fakeVATCodes{out: []vat.Code{{ID: "standard", Kind: vat.Sales, RateBasisPoints: 2100, IsDefault: true}}}
	uc := newCheckoutUseCase(t, checkoutTxnCount, cartRepo, customerRepo, &fakeCustomerCreator{}, createOrder, vatCodes, &fakeOutboxRepo{}, nil)

	result, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.NoError(t, err)
	// subtotal 1000 * 21% = 210
	require.Equal(t, int64(210), createOrder.got.TaxTotalMinorUnits)
	require.Equal(t, int64(1210), createOrder.got.TotalMinorUnits)
	require.Equal(t, int64(1210), result.TotalMinorUnits)
}

func TestCheckoutCart_generatesAPaymentLinkWhenChannelHasOneConfigured(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	paymentGen := &fakePaymentLinkGenerator{link: &integrationsDomain.PaymentLink{URL: "https://pay.example/abc"}, ok: true}
	uc := newCheckoutUseCase(t, checkoutTxnCount, cartRepo, customerRepo, &fakeCustomerCreator{}, &fakeSalesOrderCreator{}, &fakeVATCodes{}, &fakeOutboxRepo{}, paymentGen)

	result, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.NoError(t, err)
	require.NotNil(t, result.PaymentURL)
	require.Equal(t, "https://pay.example/abc", *result.PaymentURL)
}

func TestCheckoutCart_neverFailsWhenPaymentLinkGenerationErrors(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	paymentGen := &fakePaymentLinkGenerator{err: context.DeadlineExceeded}
	uc := newCheckoutUseCase(t, checkoutTxnCount, cartRepo, customerRepo, &fakeCustomerCreator{}, &fakeSalesOrderCreator{}, &fakeVATCodes{}, &fakeOutboxRepo{}, paymentGen)

	result, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.NoError(t, err)
	require.Nil(t, result.PaymentURL)
}

func TestCheckoutCart_rejectsEmptyCart(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": {ID: "cart-1", SalesChannelID: "channel-1"}}}
	uc := newCheckoutUseCase(t, 1, cartRepo, &fakeCustomerRepo{}, &fakeCustomerCreator{}, &fakeSalesOrderCreator{}, &fakeVATCodes{}, &fakeOutboxRepo{}, nil)

	_, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.ErrorIs(t, err, storefrontDomain.ErrCartEmpty)
}

func TestCheckoutCart_rejectsAlreadyCheckedOutCart(t *testing.T) {
	cart := openCartWithOneItem()
	cart.CheckedOutAt = timePtr()
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": cart}}
	uc := newCheckoutUseCase(t, 1, cartRepo, &fakeCustomerRepo{}, &fakeCustomerCreator{}, &fakeSalesOrderCreator{}, &fakeVATCodes{}, &fakeOutboxRepo{}, nil)

	_, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.ErrorIs(t, err, storefrontDomain.ErrCartAlreadyCheckedOut)
}

func TestCheckoutCart_rejectsUnknownCart(t *testing.T) {
	uc := newCheckoutUseCase(t, 1, &fakeCartRepo{}, &fakeCustomerRepo{}, &fakeCustomerCreator{}, &fakeSalesOrderCreator{}, &fakeVATCodes{}, &fakeOutboxRepo{}, nil)

	_, err := uc.Execute(context.Background(), "unknown-token", validCheckoutInput())

	require.ErrorIs(t, err, storefrontDomain.ErrCartNotFound)
}

// TestCheckoutCart_rejectsWhenChannelHasNoDefaultWarehouseConfigured guards
// the live-discovered bug this fix addresses: sales_orders.warehouse_id is
// a NOT NULL FK, so a channel with no SalesChannel.DefaultWarehouseID set
// must fail checkout with a clear typed error rather than let a raw
// invalid-uuid DB error surface as an opaque 500.
func TestCheckoutCart_rejectsWhenChannelHasNoDefaultWarehouseConfigured(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	channelRepo := &fakeChannelRepo{byID: map[string]channelsDomain.SalesChannel{"channel-1": internalChannel("channel-1")}}
	uc := appstorefront.NewCheckoutCartUseCase(
		newMockGormDB(t, 2), cartRepo, channelRepo, &fakeCustomerRepo{}, &fakeCustomerCreator{}, &fakeSalesOrderCreator{},
		&fakeVATCodes{}, &fakeOutboxRepo{}, nil, nil, nil, nil, nil,
		&fakeCouponCurrencyAmountRepo{}, &fakeExchangeRateRepo{}, nil,
	)

	_, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.ErrorIs(t, err, storefrontDomain.ErrChannelWarehouseNotConfigured)
}

// shippingCheckoutTxnCount adds one transaction over checkoutTxnCount --
// estimateShipping's own read-only lookup of the tenant's MyParcel
// connection + its ShippingConnectionSettings.
const shippingCheckoutTxnCount = checkoutTxnCount + 1

// couponCheckoutTxnCount adds one transaction over checkoutTxnCount --
// resolveCouponDiscount's own read-only lookup of the coupon by code.
const couponCheckoutTxnCount = checkoutTxnCount + 1

// couponCheckoutTxnCountWithIncrement adds a second transaction on top of
// that -- IncrementTimesUsed's own write, which only runs after a
// successful checkout with a coupon actually attached.
const couponCheckoutTxnCountWithIncrement = couponCheckoutTxnCount + 1

func TestCheckoutCart_addsShippingCostFromTheCheapestMyParcelOption(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	createOrder := &fakeSalesOrderCreator{}
	connRepo := &fakeConnectionRepo{byTenant: []integrationsDomain.Connection{{ID: "conn-1", Provider: integrationsDomain.ProviderMyParcel}}}
	settingsRepo := &fakeShippingSettingsRepo{out: &shippingDomain.ShippingConnectionSettings{ConnectionID: "conn-1", DefaultCarrier: shippingDomain.CarrierPostNL}}
	estimator := &fakeDeliveryPriceEstimator{out: []shippingDomain.DeliveryPriceOption{
		{PriceComment: "Evening", AmountMinorUnits: 895, Currency: "EUR"},
		{PriceComment: "Standard", AmountMinorUnits: 495, Currency: "EUR"},
	}}
	uc := appstorefront.NewCheckoutCartUseCase(
		newMockGormDB(t, shippingCheckoutTxnCount), cartRepo, checkoutChannelRepo(), customerRepo, &fakeCustomerCreator{}, createOrder,
		&fakeVATCodes{}, &fakeOutboxRepo{}, nil, connRepo, settingsRepo, estimator, nil,
		&fakeCouponCurrencyAmountRepo{}, &fakeExchangeRateRepo{}, nil,
	)

	addr := appstorefront.CheckoutAddressInput{FirstName: "A", LastName: "B", Address1: "Damrak 1", City: "Amsterdam", Postcode: "1012 LG", Country: "NL"}
	result, err := uc.Execute(context.Background(), "token-1", appstorefront.CheckoutInput{Email: "shopper@example.com", Billing: addr, Shipping: addr})

	require.NoError(t, err)
	require.Equal(t, int64(495), createOrder.got.ShippingTotalMinorUnits)
	require.Equal(t, "myparcel", createOrder.got.ShippingMethod)
	require.Equal(t, "Standard", createOrder.got.ShippingMethodTitle)
	require.Equal(t, int64(1495), createOrder.got.TotalMinorUnits) // 1000 subtotal + 495 shipping, no tax configured
	require.Equal(t, int64(1495), result.TotalMinorUnits)
	require.Equal(t, "conn-1", estimator.gotInput.ConnectionID)
	require.Equal(t, "NL", estimator.gotInput.CC)
	require.Equal(t, "1012 LG", estimator.gotInput.PostalCode)
	require.Equal(t, "1", estimator.gotInput.Number)
	require.Equal(t, shippingDomain.CarrierPostNL, estimator.gotInput.Carrier)
}

func TestCheckoutCart_usesTheShopperChosenShippingOptionOverTheCheapest(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	createOrder := &fakeSalesOrderCreator{}
	connRepo := &fakeConnectionRepo{byTenant: []integrationsDomain.Connection{{ID: "conn-1", Provider: integrationsDomain.ProviderMyParcel}}}
	estimator := &fakeDeliveryPriceEstimator{out: []shippingDomain.DeliveryPriceOption{
		{PriceComment: "Evening", AmountMinorUnits: 895, Currency: "EUR"},
		{PriceComment: "Standard", AmountMinorUnits: 495, Currency: "EUR"},
	}}
	uc := appstorefront.NewCheckoutCartUseCase(
		newMockGormDB(t, shippingCheckoutTxnCount), cartRepo, checkoutChannelRepo(), customerRepo, &fakeCustomerCreator{}, createOrder,
		&fakeVATCodes{}, &fakeOutboxRepo{}, nil, connRepo, &fakeShippingSettingsRepo{}, estimator, nil,
		&fakeCouponCurrencyAmountRepo{}, &fakeExchangeRateRepo{}, nil,
	)

	addr := appstorefront.CheckoutAddressInput{FirstName: "A", LastName: "B", Address1: "Damrak 1", City: "Amsterdam", Postcode: "1012 LG", Country: "NL"}
	_, err := uc.Execute(context.Background(), "token-1", appstorefront.CheckoutInput{
		Email: "shopper@example.com", Billing: addr, Shipping: addr, ShippingMethodTitle: "Evening",
	})

	require.NoError(t, err)
	require.Equal(t, int64(895), createOrder.got.ShippingTotalMinorUnits)
	require.Equal(t, "Evening", createOrder.got.ShippingMethodTitle)
}

func TestCheckoutCart_fallsBackToCheapestWhenChosenShippingOptionNoLongerExists(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	createOrder := &fakeSalesOrderCreator{}
	connRepo := &fakeConnectionRepo{byTenant: []integrationsDomain.Connection{{ID: "conn-1", Provider: integrationsDomain.ProviderMyParcel}}}
	estimator := &fakeDeliveryPriceEstimator{out: []shippingDomain.DeliveryPriceOption{{PriceComment: "Standard", AmountMinorUnits: 495, Currency: "EUR"}}}
	uc := appstorefront.NewCheckoutCartUseCase(
		newMockGormDB(t, shippingCheckoutTxnCount), cartRepo, checkoutChannelRepo(), customerRepo, &fakeCustomerCreator{}, createOrder,
		&fakeVATCodes{}, &fakeOutboxRepo{}, nil, connRepo, &fakeShippingSettingsRepo{}, estimator, nil,
		&fakeCouponCurrencyAmountRepo{}, &fakeExchangeRateRepo{}, nil,
	)

	addr := appstorefront.CheckoutAddressInput{FirstName: "A", LastName: "B", Address1: "Damrak 1", City: "Amsterdam", Postcode: "1012 LG", Country: "NL"}
	_, err := uc.Execute(context.Background(), "token-1", appstorefront.CheckoutInput{
		Email: "shopper@example.com", Billing: addr, Shipping: addr, ShippingMethodTitle: "Next-day (no longer offered)",
	})

	require.NoError(t, err)
	require.Equal(t, int64(495), createOrder.got.ShippingTotalMinorUnits)
	require.Equal(t, "Standard", createOrder.got.ShippingMethodTitle)
}

func TestCheckoutCart_skipsShippingEstimateWhenNoHouseNumberCanBeParsed(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	createOrder := &fakeSalesOrderCreator{}
	connRepo := &fakeConnectionRepo{byTenant: []integrationsDomain.Connection{{ID: "conn-1", Provider: integrationsDomain.ProviderMyParcel}}}
	settingsRepo := &fakeShippingSettingsRepo{}
	estimator := &fakeDeliveryPriceEstimator{out: []shippingDomain.DeliveryPriceOption{{PriceComment: "Standard", AmountMinorUnits: 495, Currency: "EUR"}}}
	uc := appstorefront.NewCheckoutCartUseCase(
		newMockGormDB(t, checkoutTxnCount), cartRepo, checkoutChannelRepo(), customerRepo, &fakeCustomerCreator{}, createOrder,
		&fakeVATCodes{}, &fakeOutboxRepo{}, nil, connRepo, settingsRepo, estimator, nil,
		&fakeCouponCurrencyAmountRepo{}, &fakeExchangeRateRepo{}, nil,
	)

	addr := appstorefront.CheckoutAddressInput{FirstName: "A", LastName: "B", Address1: "Damrak", City: "Amsterdam", Postcode: "1012 LG", Country: "NL"}
	_, err := uc.Execute(context.Background(), "token-1", appstorefront.CheckoutInput{Email: "shopper@example.com", Billing: addr, Shipping: addr})

	require.NoError(t, err)
	require.Zero(t, createOrder.got.ShippingTotalMinorUnits)
	require.Empty(t, createOrder.got.ShippingMethod)
}

func TestCheckoutCart_skipsShippingEstimateForAnUnsupportedCountry(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	createOrder := &fakeSalesOrderCreator{}
	connRepo := &fakeConnectionRepo{byTenant: []integrationsDomain.Connection{{ID: "conn-1", Provider: integrationsDomain.ProviderMyParcel}}}
	estimator := &fakeDeliveryPriceEstimator{err: shippingDomain.ErrDeliveryEstimateUnsupportedCountry}
	uc := appstorefront.NewCheckoutCartUseCase(
		newMockGormDB(t, checkoutTxnCount), cartRepo, checkoutChannelRepo(), customerRepo, &fakeCustomerCreator{}, createOrder,
		&fakeVATCodes{}, &fakeOutboxRepo{}, nil, connRepo, &fakeShippingSettingsRepo{}, estimator, nil,
		&fakeCouponCurrencyAmountRepo{}, &fakeExchangeRateRepo{}, nil,
	)

	addr := appstorefront.CheckoutAddressInput{FirstName: "A", LastName: "B", Address1: "Main St 1", City: "Berlin", Postcode: "10115", Country: "DE"}
	_, err := uc.Execute(context.Background(), "token-1", appstorefront.CheckoutInput{Email: "shopper@example.com", Billing: addr, Shipping: addr})

	require.NoError(t, err)
	require.Zero(t, createOrder.got.ShippingTotalMinorUnits)
}

func TestCheckoutCart_skipsShippingEstimateWhenNoMyParcelConnectionExists(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	createOrder := &fakeSalesOrderCreator{}
	estimator := &fakeDeliveryPriceEstimator{out: []shippingDomain.DeliveryPriceOption{{PriceComment: "Standard", AmountMinorUnits: 495, Currency: "EUR"}}}
	uc := appstorefront.NewCheckoutCartUseCase(
		newMockGormDB(t, shippingCheckoutTxnCount), cartRepo, checkoutChannelRepo(), customerRepo, &fakeCustomerCreator{}, createOrder,
		&fakeVATCodes{}, &fakeOutboxRepo{}, nil, &fakeConnectionRepo{}, &fakeShippingSettingsRepo{}, estimator, nil,
		&fakeCouponCurrencyAmountRepo{}, &fakeExchangeRateRepo{}, nil,
	)

	_, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.NoError(t, err)
	require.Zero(t, createOrder.got.ShippingTotalMinorUnits)
}

func openCartWithOneItemAndCoupon(code string) storefrontDomain.Cart {
	cart := openCartWithOneItem()
	cart.CouponCode = &code
	return cart
}

func TestCheckoutCart_appliesCouponDiscountToTotal(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItemAndCoupon("SUMMER10")}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	createOrder := &fakeSalesOrderCreator{}
	couponRepo := &fakeCouponRepoForCheckout{byCode: map[string]couponsDomain.Coupon{"SUMMER10": redeemableCoupon()}}
	uc := appstorefront.NewCheckoutCartUseCase(
		newMockGormDB(t, couponCheckoutTxnCountWithIncrement), cartRepo, checkoutChannelRepo(), customerRepo, &fakeCustomerCreator{}, createOrder,
		&fakeVATCodes{}, &fakeOutboxRepo{}, nil, nil, nil, nil, couponRepo,
		&fakeCouponCurrencyAmountRepo{}, &fakeExchangeRateRepo{}, nil,
	)

	result, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.NoError(t, err)
	// subtotal 1000, coupon 10% off -> 100 discount
	require.Equal(t, int64(100), createOrder.got.DiscountTotalMinorUnits)
	require.Equal(t, "SUMMER10", createOrder.got.CouponCode)
	require.Equal(t, int64(900), createOrder.got.TotalMinorUnits)
	require.Equal(t, int64(900), result.TotalMinorUnits)
	require.Equal(t, "coupon-1", couponRepo.incrementedID)
}

func TestCheckoutCart_convertsFixedCouponIntoTheChannelsCurrency(t *testing.T) {
	couponCode := "TENOFF"
	usdCart := storefrontDomain.Cart{
		ID: "cart-1", SalesChannelID: "channel-usd", Token: "token-1", CouponCode: &couponCode,
		Items: []storefrontDomain.CartItem{{SKUID: "sku-1", SKUCode: "SKU-A", ProductName: "Widget", Quantity: 2, PriceMinorUnits: 1200, CurrencyCode: "USD"}},
	}
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": usdCart}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	createOrder := &fakeSalesOrderCreator{}
	fixedCoupon := couponsDomain.Coupon{ID: "coupon-1", Code: "TENOFF", DiscountType: couponsDomain.DiscountTypeFixed, DiscountValue: 1000, Active: true}
	couponRepo := &fakeCouponRepoForCheckout{byCode: map[string]couponsDomain.Coupon{"TENOFF": fixedCoupon}}
	fxRepo := &fakeExchangeRateRepo{byCurrency: map[string]fxDomain.ExchangeRate{"USD": {CurrencyCode: "USD", RateMicros: 1_087_600}}}
	uc := appstorefront.NewCheckoutCartUseCase(
		newMockGormDB(t, couponCheckoutTxnCountWithIncrement), cartRepo, checkoutChannelRepo(), customerRepo, &fakeCustomerCreator{}, createOrder,
		&fakeVATCodes{}, &fakeOutboxRepo{}, nil, nil, nil, nil, couponRepo,
		&fakeCouponCurrencyAmountRepo{}, fxRepo, nil,
	)

	_, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.NoError(t, err)
	// coupon.DiscountValue (1000, tenant-default-currency minor units)
	// converted via the 1.0876 USD rate -> 1088, same rounding
	// domain/fx.ExchangeRate.Convert uses everywhere else.
	require.Equal(t, int64(1088), createOrder.got.DiscountTotalMinorUnits)
	require.Equal(t, "USD", createOrder.got.CurrencyCode)
}

func TestCheckoutCart_failsWhenAttachedCouponIsNoLongerRedeemable(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItemAndCoupon("SUMMER10")}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	inactive := redeemableCoupon()
	inactive.Active = false
	couponRepo := &fakeCouponRepoForCheckout{byCode: map[string]couponsDomain.Coupon{"SUMMER10": inactive}}
	uc := appstorefront.NewCheckoutCartUseCase(
		newMockGormDB(t, couponCheckoutTxnCount), cartRepo, checkoutChannelRepo(), customerRepo, &fakeCustomerCreator{}, &fakeSalesOrderCreator{},
		&fakeVATCodes{}, &fakeOutboxRepo{}, nil, nil, nil, nil, couponRepo,
		&fakeCouponCurrencyAmountRepo{}, &fakeExchangeRateRepo{}, nil,
	)

	_, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.ErrorIs(t, err, couponsDomain.ErrCouponNotRedeemable)
}

func TestCheckoutCart_failsWhenCartNoLongerMeetsCouponMinimum(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItemAndCoupon("SUMMER10")}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	min := int64(100000)
	tooHigh := redeemableCoupon()
	tooHigh.MinSubtotalMinorUnits = &min
	couponRepo := &fakeCouponRepoForCheckout{byCode: map[string]couponsDomain.Coupon{"SUMMER10": tooHigh}}
	uc := appstorefront.NewCheckoutCartUseCase(
		newMockGormDB(t, couponCheckoutTxnCount), cartRepo, checkoutChannelRepo(), customerRepo, &fakeCustomerCreator{}, &fakeSalesOrderCreator{},
		&fakeVATCodes{}, &fakeOutboxRepo{}, nil, nil, nil, nil, couponRepo,
		&fakeCouponCurrencyAmountRepo{}, &fakeExchangeRateRepo{}, nil,
	)

	_, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.ErrorIs(t, err, couponsDomain.ErrCouponMinSubtotalNotMet)
}

func TestCheckoutCart_noCouponAttachedSkipsCouponResolutionEntirely(t *testing.T) {
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	createOrder := &fakeSalesOrderCreator{}
	uc := newCheckoutUseCase(t, checkoutTxnCount, cartRepo, customerRepo, &fakeCustomerCreator{}, createOrder, &fakeVATCodes{}, &fakeOutboxRepo{}, nil)

	_, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

	require.NoError(t, err)
	require.Zero(t, createOrder.got.DiscountTotalMinorUnits)
	require.Empty(t, createOrder.got.CouponCode)
}

func TestCheckoutCart_paymentLinkDescriptionIsInTheStoreLanguage(t *testing.T) {
	for lang, want := range map[locale.Locale]string{locale.English: "Order #", locale.Dutch: "Bestelling #", locale.Portuguese: "Pedido #"} {
		cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": openCartWithOneItem()}}
		customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
		paymentGen := &fakePaymentLinkGenerator{link: &integrationsDomain.PaymentLink{URL: "https://pay.example/abc"}, ok: true}
		channel := internalChannelWithWarehouse("channel-1", "wh-1")
		channel.StorefrontLocale = lang
		createOrder := &fakeSalesOrderCreator{}
		uc := appstorefront.NewCheckoutCartUseCase(
			newMockGormDB(t, checkoutTxnCount), cartRepo, &fakeChannelRepo{byID: map[string]channelsDomain.SalesChannel{"channel-1": channel}},
			customerRepo, &fakeCustomerCreator{}, createOrder, &fakeVATCodes{}, &fakeOutboxRepo{}, paymentGen,
			nil, nil, nil, nil, &fakeCouponCurrencyAmountRepo{}, &fakeExchangeRateRepo{}, nil,
		)

		result, err := uc.Execute(context.Background(), "token-1", validCheckoutInput())

		require.NoError(t, err)
		require.Equal(t, want+result.OrderNumber, paymentGen.gotDescription, lang)
	}
}

// Shipping that includes VAT is split over the goods' codes and sent as
// charge lines; what Stripe is asked for, the order total and the
// shopper's total all agree.
func TestCheckoutCart_shippingIncludingVATIsChargeLinesAndTotalsAgree(t *testing.T) {
	cart := openCartWithOneItem()
	cartRepo := &fakeCartRepo{byToken: map[string]storefrontDomain.Cart{"token-1": cart}}
	customerRepo := &fakeCustomerRepo{byEmail: map[string]customersDomain.Customer{"shopper@example.com": {ID: "existing-customer-1"}}}
	channels := checkoutChannelRepo()
	ch := channels.byID["channel-1"]
	ch.ShippingIncludesVAT = true
	channels.byID["channel-1"] = ch
	createOrder := &fakeSalesOrderCreator{}
	vatCodes := &fakeVATCodes{out: []vat.Code{{ID: "standard", Kind: vat.Sales, RateBasisPoints: 2100, IsDefault: true}}}
	estimator := &fakeDeliveryPriceEstimator{out: []shippingDomain.DeliveryPriceOption{{PriceComment: "Standard", AmountMinorUnits: 605, Currency: "EUR"}}}
	newUC := func(n int) *appstorefront.CheckoutCartUseCase {
		return appstorefront.NewCheckoutCartUseCase(
			newMockGormDB(t, n), cartRepo, channels, customerRepo, &fakeCustomerCreator{}, createOrder,
			vatCodes, &fakeOutboxRepo{}, nil,
			&fakeConnectionRepo{byTenant: []integrationsDomain.Connection{{ID: "conn-1", Provider: integrationsDomain.ProviderMyParcel}}},
			&fakeShippingSettingsRepo{out: &shippingDomain.ShippingConnectionSettings{ConnectionID: "conn-1", DefaultCarrier: shippingDomain.CarrierPostNL}},
			estimator, nil, &fakeCouponCurrencyAmountRepo{}, &fakeExchangeRateRepo{}, nil,
		)
	}
	addr := appstorefront.CheckoutAddressInput{FirstName: "A", LastName: "B", Address1: "Damrak 1", City: "Amsterdam", Postcode: "1012 LG", Country: "NL"}

	estimate, err := newUC(shippingCheckoutTxnCount).EstimateTotal(context.Background(), "token-1", addr, "")
	require.NoError(t, err)
	result, err := newUC(shippingCheckoutTxnCount).Execute(context.Background(), "token-1", appstorefront.CheckoutInput{Email: "shopper@example.com", Billing: addr, Shipping: addr})
	require.NoError(t, err)

	assert.Equal(t, int64(1000+210+605), estimate.TotalMinorUnits, "the shipping price shown is what is paid")
	assert.Equal(t, estimate.TotalMinorUnits, createOrder.got.TotalMinorUnits)
	assert.Equal(t, estimate.TotalMinorUnits, result.TotalMinorUnits)
	require.Len(t, createOrder.got.ChargeLines, 1)
	c := createOrder.got.ChargeLines[0]
	assert.Equal(t, omsDomain.LineKindShipping, c.Kind)
	assert.Equal(t, int64(605), c.TotalMinorUnits)
	assert.True(t, c.TotalIncludesTax)
	assert.Equal(t, int64(105), *c.TotalTaxMinorUnits)
	assert.Equal(t, int64(210+105), createOrder.got.TaxTotalMinorUnits)
}
