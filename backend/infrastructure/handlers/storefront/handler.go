// Package storefront wires CommerceOS' authenticated public-storefront API
// (see api/storefront's doc comment) to its use cases. Every route here
// authenticates via a storefront API key resolved to a tenant (and, for
// the cart/checkout routes, a specific internal sales channel) at request
// time -- there is no JWT, so this handler (not middleware.JWT) owns
// establishing tenant context, then behaves like any other handler package
// from there.
package storefront

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genstorefront "github.com/adirkuhn/commerceos/api/storefront"
	appapikeys "github.com/adirkuhn/commerceos/application/apikeys"
	appcollections "github.com/adirkuhn/commerceos/application/collections"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	appinventory "github.com/adirkuhn/commerceos/application/inventory"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	appnewsletter "github.com/adirkuhn/commerceos/application/newsletter"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	apppms "github.com/adirkuhn/commerceos/application/pms"
	apposting "github.com/adirkuhn/commerceos/application/posting"
	appreports "github.com/adirkuhn/commerceos/application/reports"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	appstorefront "github.com/adirkuhn/commerceos/application/storefront"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	apptheme "github.com/adirkuhn/commerceos/application/theme"
	apikeysDomain "github.com/adirkuhn/commerceos/domain/apikeys"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	reviewsDomain "github.com/adirkuhn/commerceos/domain/reviews"
	storefrontDomain "github.com/adirkuhn/commerceos/domain/storefront"
	"github.com/adirkuhn/commerceos/infrastructure/carriers"
	"github.com/adirkuhn/commerceos/infrastructure/emailcompose"
	newsletterhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/newsletter"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/revolut"
	"github.com/adirkuhn/commerceos/infrastructure/stripe"
)

type resolveAPIKeyUC interface {
	Execute(ctx context.Context, plaintextKey string) (apikeysDomain.ResolvedAPIKey, error)
}

type getCartRecommendationsUC interface {
	Execute(ctx context.Context, lines []appreports.CartLine) (*appreports.CartRecommendationsReport, error)
}

type createCartUC interface {
	Execute(ctx context.Context, salesChannelID string) (*storefrontDomain.Cart, error)
}

type getCartUC interface {
	Execute(ctx context.Context, token string) (*appstorefront.CartResult, error)
}

type updateCartItemsUC interface {
	Execute(ctx context.Context, token string, lines []appstorefront.UpdateCartItemLineInput) (*appstorefront.CartResult, error)
}

type applyCouponUC interface {
	Execute(ctx context.Context, token string, code string) (*appstorefront.CartResult, error)
}

type checkoutCartUC interface {
	Execute(ctx context.Context, token string, in appstorefront.CheckoutInput) (*appstorefront.CheckoutResult, error)
}

type getShippingOptionsUC interface {
	Execute(ctx context.Context, shipping appstorefront.CheckoutAddressInput) []appstorefront.ShippingOption
}

type listProductsUC interface {
	Execute(ctx context.Context, salesChannelID string, in appstorefront.ListProductsInput) (*appstorefront.ListProductsResult, error)
}

type getProductUC interface {
	Execute(ctx context.Context, salesChannelID, productID string) (*appstorefront.ProductDetail, error)
}

type getProductRecommendationsUC interface {
	Execute(ctx context.Context, salesChannelID, productID string) ([]appstorefront.ProductSummary, error)
}

type listCategoriesUC interface {
	Execute(ctx context.Context) ([]pmsDomain.Category, error)
}

type lookupOrderUC interface {
	Execute(ctx context.Context, salesChannelID, orderNumber, email string) (*appstorefront.OrderStatus, error)
}

type submitReviewUC interface {
	Execute(ctx context.Context, in appstorefront.SubmitReviewInput) (*reviewsDomain.Review, error)
}

type listReviewsUC interface {
	Execute(ctx context.Context, in appstorefront.ListReviewsInput) (*appstorefront.ReviewsResult, error)
}

type createWishlistUC interface {
	Execute(ctx context.Context, salesChannelID string) (*storefrontDomain.Wishlist, error)
}

type getWishlistUC interface {
	Execute(ctx context.Context, token string) (*storefrontDomain.Wishlist, error)
}

type toggleWishlistItemUC interface {
	Execute(ctx context.Context, token, productID string) (*storefrontDomain.Wishlist, error)
}

type requestMagicLinkUC interface {
	Execute(ctx context.Context, in appstorefront.RequestMagicLinkInput) error
}

type verifyMagicLinkUC interface {
	Execute(ctx context.Context, salesChannelID, token string) (*storefrontDomain.CustomerSession, error)
}

type getAccountUC interface {
	Execute(ctx context.Context, salesChannelID, sessionToken string) (*appstorefront.Account, error)
}

type listAccountOrdersUC interface {
	Execute(ctx context.Context, salesChannelID, sessionToken string) ([]appstorefront.AccountOrder, error)
}

type logoutUC interface {
	Execute(ctx context.Context, sessionToken string) error
}

type createPaymentIntentUC interface {
	Execute(ctx context.Context, salesChannelID, cartToken string, shipping appstorefront.CheckoutAddressInput, shippingMethodTitle string) (*appstorefront.PaymentIntentResult, error)
}

type Handler struct {
	resolveAPIKey             resolveAPIKeyUC
	getCartRecommendations    getCartRecommendationsUC
	createCart                createCartUC
	getCart                   getCartUC
	updateCartItems           updateCartItemsUC
	checkoutCart              checkoutCartUC
	listProducts              listProductsUC
	getProduct                getProductUC
	listCategories            listCategoriesUC
	lookupOrder               lookupOrderUC
	getShippingOptions        getShippingOptionsUC
	applyCoupon               applyCouponUC
	submitReview              submitReviewUC
	listReviews               listReviewsUC
	createWishlist            createWishlistUC
	getWishlist               getWishlistUC
	toggleWishlistItem        toggleWishlistItemUC
	getProductRecommendations getProductRecommendationsUC
	requestMagicLink          requestMagicLinkUC
	verifyMagicLink           verifyMagicLinkUC
	getAccount                getAccountUC
	listAccountOrders         listAccountOrdersUC
	logout                    logoutUC
	createPaymentIntent       createPaymentIntentUC
	catalog                   CatalogUseCases
	newsletter                NewsletterUseCases
}

func NewHandler(
	resolveAPIKey resolveAPIKeyUC,
	getCartRecommendations getCartRecommendationsUC,
	createCart createCartUC,
	getCart getCartUC,
	updateCartItems updateCartItemsUC,
	checkoutCart checkoutCartUC,
	listProducts listProductsUC,
	getProduct getProductUC,
	listCategories listCategoriesUC,
	lookupOrder lookupOrderUC,
	getShippingOptions getShippingOptionsUC,
	applyCoupon applyCouponUC,
	submitReview submitReviewUC,
	listReviews listReviewsUC,
	createWishlist createWishlistUC,
	getWishlist getWishlistUC,
	toggleWishlistItem toggleWishlistItemUC,
	getProductRecommendations getProductRecommendationsUC,
	requestMagicLink requestMagicLinkUC,
	verifyMagicLink verifyMagicLinkUC,
	getAccount getAccountUC,
	listAccountOrders listAccountOrdersUC,
	logout logoutUC,
	createPaymentIntent createPaymentIntentUC,
	catalog CatalogUseCases,
	newsletter NewsletterUseCases,
) *Handler {
	return &Handler{
		resolveAPIKey: resolveAPIKey, getCartRecommendations: getCartRecommendations,
		createCart: createCart, getCart: getCart, updateCartItems: updateCartItems, checkoutCart: checkoutCart,
		listProducts: listProducts, getProduct: getProduct, listCategories: listCategories, lookupOrder: lookupOrder,
		getShippingOptions: getShippingOptions, applyCoupon: applyCoupon,
		submitReview: submitReview, listReviews: listReviews,
		createWishlist: createWishlist, getWishlist: getWishlist, toggleWishlistItem: toggleWishlistItem,
		getProductRecommendations: getProductRecommendations,
		requestMagicLink:          requestMagicLink, verifyMagicLink: verifyMagicLink, getAccount: getAccount,
		listAccountOrders: listAccountOrders, logout: logout,
		createPaymentIntent: createPaymentIntent,
		catalog:             catalog,
		newsletter:          newsletter,
	}
}

var _ genstorefront.ServerInterface = (*Handler)(nil)

func Register(rg gin.IRouter, db *gorm.DB, encryptionSecret, publicBaseURL, storefrontURL string, emailClient messaging.Client) {
	salesRepo := repositories.NewSalesOrderRepo(db)
	settingsRepo := repositories.NewTenantSettingsRepo(db)
	apiKeyRepo := repositories.NewAPIKeyRepo(db)
	skuRepo := repositories.NewSKURepo(db)
	variantRepo := repositories.NewVariantRepo(db)
	barcodeAliasRepo := repositories.NewBarcodeAliasRepo(db)
	scaleCodeAliasRepo := repositories.NewScaleCodeAliasRepo(db)
	productRepo := repositories.NewProductRepo(db)
	channelRepo := repositories.NewSalesChannelRepo(db)
	overrideRepo := repositories.NewSalesChannelProductOverrideRepo(db)
	cartRepo := repositories.NewStorefrontCartRepo(db)
	customerRepo := repositories.NewCustomerRepo(db)
	vatCodes := repositories.NewVATCodeRepo(db)
	outboxRepo := repositories.NewOutboxRepository(db)
	// Shopper emails go into the tenant's sent-email history.
	sentEmails := appmc.NewRecordSentEmailUseCase(db, repositories.NewSentEmailRepo(db), outboxRepo)
	connRepo := repositories.NewConnectionRepo(db)
	lineItemRepo := repositories.NewSalesOrderLineItemRepo(db)
	stockMovementLinkRepo := repositories.NewSalesOrderLineItemStockMovementRepo(db)
	stockMovementRepo := repositories.NewStockMovementRepo(db)
	batchRepo := repositories.NewBatchRepo(db)
	categoryRepo := repositories.NewCategoryRepo(db)
	mediaRepo := repositories.NewMediaRepo(db)
	shippingSettingsRepo := repositories.NewShippingConnectionSettingsRepo(db)
	couponRepo := repositories.NewCouponRepo(db)
	reviewRepo := repositories.NewReviewRepo(db)
	wishlistRepo := repositories.NewStorefrontWishlistRepo(db)
	magicLinkTokenRepo := repositories.NewStorefrontMagicLinkTokenRepo(db)
	customerSessionRepo := repositories.NewStorefrontCustomerSessionRepo(db)
	skuCurrencyPriceRepo := repositories.NewSKUCurrencyPriceRepo(db)
	fxRepo := repositories.NewExchangeRateRepo(db)
	couponCurrencyRepo := repositories.NewCouponCurrencyAmountRepo(db)

	stockLevel := appinventory.NewGetSKUStockLevelUseCase(db, stockMovementRepo, batchRepo, settingsRepo)
	recordMovement := appinventory.NewAllocateSaleStockUseCase(db, stockMovementRepo, batchRepo, outboxRepo)
	createSalesOrder := appoms.NewCreateSalesOrderUseCase(db, salesRepo, appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)), lineItemRepo, stockMovementLinkRepo, skuRepo, recordMovement, outboxRepo,
		apptax.NewSalesLineCodes(repositories.NewVATCodeRepo(db), repositories.NewExternalTaxClassLinkRepo(db), apposting.NewOrderProblems(repositories.NewPostingRepo(db), repositories.NewOutboxRepository(db), nil))).
		WithNumbers(repositories.NewSalesOrderNumberRepo(db))
	createCustomer := appcustomers.NewCreateCustomerUseCase(db, customerRepo, outboxRepo)
	generatePaymentLink := appstorefront.NewGeneratePaymentLinkUseCase(
		db, channelRepo, connRepo, stripe.NewClientFactory(), revolut.NewClientFactory(),
		encryptionSecret, publicBaseURL, outboxRepo,
	)
	estimateShipping := appshipping.NewGetDeliveryPriceEstimateUseCase(db, connRepo, carriers.NewDefaultRegistry(), encryptionSecret)
	listPOSProductCatalog := apppms.NewListPOSProductCatalogUseCase(db, apppms.NewListProductsUseCase(db, productRepo), variantRepo, skuRepo, mediaRepo, barcodeAliasRepo, scaleCodeAliasRepo)
	getCartRecommendations := appreports.NewGetCartRecommendationsUseCase(db, salesRepo, settingsRepo, skuRepo, skuRepo, variantRepo, productRepo)
	verifyCardPayment := appstorefront.NewVerifyCardPaymentUseCase(db, channelRepo, connRepo, stripe.NewClientFactory(), encryptionSecret)
	checkoutCart := appstorefront.NewCheckoutCartUseCase(
		db, cartRepo, channelRepo, customerRepo, createCustomer, createSalesOrder, vatCodes, outboxRepo, generatePaymentLink,
		connRepo, shippingSettingsRepo, estimateShipping, couponRepo, couponCurrencyRepo, fxRepo, verifyCardPayment,
	)
	createPaymentIntent := appstorefront.NewCreatePaymentIntentUseCase(db, channelRepo, connRepo, stripe.NewClientFactory(), encryptionSecret, checkoutCart)

	listProducts := appstorefront.NewListProductsUseCase(db, channelRepo, overrideRepo, listPOSProductCatalog, productRepo, categoryRepo, skuCurrencyPriceRepo, fxRepo,
		appinventory.NewGetStockLevelsUseCase(db, stockMovementRepo, batchRepo, settingsRepo))
	getProduct := appstorefront.NewGetProductUseCase(db, channelRepo, overrideRepo, productRepo, variantRepo, skuRepo, mediaRepo, skuCurrencyPriceRepo, fxRepo, stockLevel)
	collectionDeps := appcollections.Deps{DB: db, Repo: repositories.NewCollectionRepo(db), Outbox: outboxRepo, Now: time.Now}
	assetURLs := apptheme.NewResolveAssetURLsUseCase(apptheme.Deps{DB: db, Assets: repositories.NewThemeAssetRepo(db)})
	catalog := CatalogUseCases{
		ListCollectionProducts: appstorefront.NewListCollectionProductsUseCase(appcollections.NewResolveCollectionProductsUseCase(collectionDeps), listProducts),
		ListCollections:        appstorefront.NewListStorefrontCollectionsUseCase(appcollections.NewListCollectionsUseCase(collectionDeps), assetURLs),
		GetCollection:          appstorefront.NewGetStorefrontCollectionUseCase(appcollections.NewGetPublishedCollectionUseCase(collectionDeps), assetURLs),
		GetProductBySlug:       appstorefront.NewGetProductBySlugUseCase(db, productRepo, getProduct),
		GetStoreInfo:           appstorefront.NewGetStoreInfoUseCase(db, channelRepo, settingsRepo),
		GetSitemap:             appstorefront.NewGetSitemapUseCase(db, channelRepo, overrideRepo, productRepo, appcollections.NewListCollectionsUseCase(collectionDeps)),
		ListSlowMovingProducts: appstorefront.NewListSlowMovingProductsUseCase(
			appreports.NewGetSlowMovingProductsReportUseCase(
				db,
				appinventory.NewListStockLevelsUseCase(db, stockMovementRepo, batchRepo, settingsRepo),
				appreports.NewGetProductPerformanceReportUseCase(db, salesRepo, settingsRepo, skuRepo),
				skuRepo, variantRepo, productRepo,
			),
			time.Now,
		),
	}

	h := NewHandler(
		appapikeys.NewResolveAPIKeyUseCase(db, apiKeyRepo, channelRepo),
		getCartRecommendations,
		appstorefront.NewCreateCartUseCase(db, channelRepo, cartRepo, outboxRepo),
		appstorefront.NewGetCartUseCase(db, cartRepo, couponRepo, couponCurrencyRepo, fxRepo),
		appstorefront.NewUpdateCartItemsUseCase(db, cartRepo, channelRepo, skuRepo, variantRepo, productRepo, overrideRepo, skuCurrencyPriceRepo, fxRepo, stockLevel, couponRepo, couponCurrencyRepo, outboxRepo),
		checkoutCart,
		listProducts,
		getProduct,
		appstorefront.NewListCategoriesUseCase(db, categoryRepo),
		appstorefront.NewLookupOrderUseCase(db, salesRepo),
		appstorefront.NewGetShippingOptionsUseCase(db, connRepo, shippingSettingsRepo, estimateShipping),
		appstorefront.NewApplyCouponUseCase(db, cartRepo, couponRepo, couponCurrencyRepo, fxRepo, outboxRepo),
		appstorefront.NewSubmitReviewUseCase(db, channelRepo, overrideRepo, productRepo, reviewRepo, outboxRepo),
		appstorefront.NewListReviewsUseCase(db, reviewRepo),
		appstorefront.NewCreateWishlistUseCase(db, channelRepo, wishlistRepo, outboxRepo),
		appstorefront.NewGetWishlistUseCase(db, wishlistRepo),
		appstorefront.NewToggleWishlistItemUseCase(db, wishlistRepo, channelRepo, overrideRepo, productRepo, outboxRepo),
		appstorefront.NewGetProductRecommendationsUseCase(db, channelRepo, overrideRepo, productRepo, variantRepo, skuRepo, mediaRepo, skuCurrencyPriceRepo, fxRepo, getCartRecommendations),
		appstorefront.NewRequestMagicLinkUseCase(db, channelRepo, customerRepo, createCustomer, magicLinkTokenRepo,
			appmc.NewRecordingEmailClient(emailClient, sentEmails, mcDomain.SentEmailSourceSignInLink), emailcompose.New(db), storefrontURL, outboxRepo),
		appstorefront.NewVerifyMagicLinkUseCase(db, magicLinkTokenRepo, customerSessionRepo, outboxRepo),
		appstorefront.NewGetAccountUseCase(db, customerSessionRepo, customerRepo),
		appstorefront.NewListAccountOrdersUseCase(db, customerSessionRepo, salesRepo),
		appstorefront.NewLogoutUseCase(db, customerSessionRepo, outboxRepo),
		createPaymentIntent,
		catalog,
		newsletterUseCases(db, encryptionSecret, appmc.NewRecordingEmailClient(emailClient, sentEmails, mcDomain.SentEmailSourceNewsletter), storefrontURL),
	)
	genstorefront.RegisterHandlers(rg, h)
}

func newsletterUseCases(db *gorm.DB, encryptionSecret string, emailClient messaging.Client, storefrontURL string) NewsletterUseCases {
	d := newsletterhandler.NewDeps(db, encryptionSecret, emailClient, storefrontURL)
	return NewsletterUseCases{
		Subscribe: appnewsletter.NewSubscribeUseCase(d), Confirm: appnewsletter.NewConfirmUseCase(d), Unsubscribe: appnewsletter.NewUnsubscribeUseCase(d),
	}
}
