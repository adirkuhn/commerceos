package main

import (
	"fmt"
	"log"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"


	genassets "github.com/adirkuhn/commerceos/api/assets"
	genbank "github.com/adirkuhn/commerceos/api/bank"
	genbolconfirmations "github.com/adirkuhn/commerceos/api/bolconfirmations"
	genbookkeeping "github.com/adirkuhn/commerceos/api/bookkeeping"
	gencollections "github.com/adirkuhn/commerceos/api/collections"
	gencoupons "github.com/adirkuhn/commerceos/api/coupons"
	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	gencustomfields "github.com/adirkuhn/commerceos/api/customfields"
	gendashboard "github.com/adirkuhn/commerceos/api/dashboard"
	genemailin "github.com/adirkuhn/commerceos/api/emailin"
	genemailintegration "github.com/adirkuhn/commerceos/api/emailintegration"
	genrouteplanner "github.com/adirkuhn/commerceos/api/routeplanner"
	genfx "github.com/adirkuhn/commerceos/api/fx"
	genia "github.com/adirkuhn/commerceos/api/iam"
	genincoming "github.com/adirkuhn/commerceos/api/incoming"
	genintegrations "github.com/adirkuhn/commerceos/api/integrations"
	geninventory "github.com/adirkuhn/commerceos/api/inventory"
	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	genjournal "github.com/adirkuhn/commerceos/api/journal"
	genlayouts "github.com/adirkuhn/commerceos/api/layouts"
	genledger "github.com/adirkuhn/commerceos/api/ledger"
	genlookups "github.com/adirkuhn/commerceos/api/lookups"
	genmbimport "github.com/adirkuhn/commerceos/api/mbimport"
	genmessagecenter "github.com/adirkuhn/commerceos/api/messagecenter"
	gennewsletter "github.com/adirkuhn/commerceos/api/newsletter"
	gennotifications "github.com/adirkuhn/commerceos/api/notifications"
	genoms "github.com/adirkuhn/commerceos/api/oms"
	genorderpayments "github.com/adirkuhn/commerceos/api/orderpayments"
	genpms "github.com/adirkuhn/commerceos/api/pms"
	genpos "github.com/adirkuhn/commerceos/api/pos"
	genprocurement "github.com/adirkuhn/commerceos/api/procurement"
	genpromotions "github.com/adirkuhn/commerceos/api/promotions"
	genpurchaseplanning "github.com/adirkuhn/commerceos/api/purchaseplanning"
	genquoteonline "github.com/adirkuhn/commerceos/api/quoteonline"
	genquotes "github.com/adirkuhn/commerceos/api/quotes"
	genreports "github.com/adirkuhn/commerceos/api/reports"
	genreviews "github.com/adirkuhn/commerceos/api/reviews"
	genscannerauth "github.com/adirkuhn/commerceos/api/scannerauth"
	genscanning "github.com/adirkuhn/commerceos/api/scanning"
	genscheduler "github.com/adirkuhn/commerceos/api/scheduler"
	gensearch "github.com/adirkuhn/commerceos/api/search"
	genpaymentmethods "github.com/adirkuhn/commerceos/api/paymentmethods"
	gensenders "github.com/adirkuhn/commerceos/api/senders"
	gensettings "github.com/adirkuhn/commerceos/api/settings"
	gensetup "github.com/adirkuhn/commerceos/api/setup"
	genshipping "github.com/adirkuhn/commerceos/api/shipping"
	genstatements "github.com/adirkuhn/commerceos/api/statements"
	genstockexpiry "github.com/adirkuhn/commerceos/api/stockexpiry"
	genstorefront "github.com/adirkuhn/commerceos/api/storefront"
	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	genshippingsetup "github.com/adirkuhn/commerceos/api/shippingsetup"
	genhandover "github.com/adirkuhn/commerceos/api/handover"
	gensupplierissues "github.com/adirkuhn/commerceos/api/supplierissues"
	gensuppliers "github.com/adirkuhn/commerceos/api/suppliers"
	gentax "github.com/adirkuhn/commerceos/api/tax"
	gentheme "github.com/adirkuhn/commerceos/api/theme"
	genvatreturn "github.com/adirkuhn/commerceos/api/vatreturn"
	genweightportions "github.com/adirkuhn/commerceos/api/weightportions"
	genwhatsapp "github.com/adirkuhn/commerceos/api/whatsapp"
	genworkflows "github.com/adirkuhn/commerceos/api/workflows"
	appsettings "github.com/adirkuhn/commerceos/application/settings"
	"github.com/adirkuhn/commerceos/domain/messaging"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/bankfeeds"
	emailininfra "github.com/adirkuhn/commerceos/infrastructure/emailin"
	assetshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/assets"
	assistanthandler "github.com/adirkuhn/commerceos/infrastructure/handlers/assistant"
	bankhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/bank"
	bolconfirmationshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/bolconfirmations"
	bookkeepinghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/bookkeeping"
	collectionshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/collections"
	couponshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/coupons"
	customershandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customers"
	customfieldshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customfields"
	dashboardhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/dashboard"
	deadlettershandler "github.com/adirkuhn/commerceos/infrastructure/handlers/deadletters"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
	emailinhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/emailin"
	emailintegrationhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/emailintegration"
	routeplannerhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/routeplanner"
	fxhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/fx"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/iam"
	incominghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/incoming"
	ocrclient "github.com/adirkuhn/commerceos/infrastructure/ocr"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/integrations"
	inventoryhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/inventory"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	journalhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/journal"
	layoutshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/layouts"
	lookupshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/lookups"
	mbimporthandler "github.com/adirkuhn/commerceos/infrastructure/handlers/mbimport"
	messagecenterhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/messagecenter"
	newsletterhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/newsletter"
	notificationshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/notifications"
	omshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/oms"
	orderpaymentshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/orderpayments"
	pmshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/pms"
	poshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/pos"
	procurementhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/procurement"
	promotionshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/promotions"
	purchaseplanninghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/purchaseplanning"
	quoteonlinehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/quoteonline"
	quoteshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/quotes"
	reportshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/reports"
	reviewshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/reviews"
	scannerauthhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/scannerauth"
	scanninghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/scanning"
	schedulerhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/scheduler"
	searchhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/search"
	paymentmethodshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/paymentmethods"
	sendershandler "github.com/adirkuhn/commerceos/infrastructure/handlers/senders"
	settingshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/settings"
	setuphandler "github.com/adirkuhn/commerceos/infrastructure/handlers/setup"
	shippinghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/shipping"
	statementshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/statements"
	stockexpiryhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/stockexpiry"
	storefronthandler "github.com/adirkuhn/commerceos/infrastructure/handlers/storefront"
	deliverieshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/deliveries"
	shippingsetuphandler "github.com/adirkuhn/commerceos/infrastructure/handlers/shippingsetup"
	handoverhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/handover"
	supplierissueshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/supplierissues"
	supplierhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/suppliers"
	taxhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/tax"
	themehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/theme"
	vatreturnhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/vatreturn"
	webhookshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/webhooks"
	weightportionshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/weightportions"
	whatsapphandler "github.com/adirkuhn/commerceos/infrastructure/handlers/whatsapp"
	workflowshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/workflows"
	"github.com/adirkuhn/commerceos/infrastructure/lm2license"
	"github.com/adirkuhn/commerceos/infrastructure/messaging/noop"
	"github.com/adirkuhn/commerceos/infrastructure/messaging/smtp"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/publishers"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/storage"
	"github.com/adirkuhn/commerceos/infrastructure/woocommerce"
	"github.com/adirkuhn/commerceos/internal/config"
	"github.com/adirkuhn/commerceos/internal/db"
)

// buildFileStorage selects the pms.FileStorage adapter per cfg.StorageDriver.
// Kept out of infrastructure/handlers/pms so that package stays storage-
// implementation-agnostic (it only depends on the domain port).
// quoteAnswerRequests is how many requests one IP may make to the public
// quote answering page a minute: enough to read, download and answer,
// too few to guess links.
const quoteAnswerRequests = 30

func buildFileStorage(cfg config.Config) pmsDomain.FileStorage {
	s, err := storage.FromConfig(cfg)
	if err != nil {
		log.Fatalf("%v", err)
	}
	return s
}

func main() {
	cfg := config.Load()

	db, err := db.Open(cfg.DBDsn, 20)
	if err != nil {
		log.Fatalf("db connect: %v", err)
	}

	// The webhook-ingestion hot path (see infrastructure/handlers/webhooks)
	// publishes to JetStream synchronously in-request -- unlike every other
	// domain event in this app, which goes through the transactional
	// outbox and cmd/relay. RetryOnFailedConnect+MaxReconnects(-1): if
	// NATS/JetStream is down at startup or drops mid-run, Connect returns
	// immediately and the client keeps retrying in the background, so the
	// API stays up (individual webhook publishes fail over to the DB
	// fallback table -- see application/webhooks.ReceiveWebhookUseCase --
	// rather than the whole process crash-looping).
	nc, err := nats.Connect(cfg.NatsURL,
		nats.RetryOnFailedConnect(true),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2*time.Second),
	)
	if err != nil {
		log.Fatalf("nats connect: %v", err)
	}
	defer nc.Drain()
	js, err := nc.JetStream()
	if err != nil {
		log.Fatalf("jetstream: %v", err)
	}
	if err := publishers.EnsureWebhookStream(js); err != nil {
		log.Fatalf("jetstream: %v", err)
	}

	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(middleware.CORS(cfg.FrontendBaseURL))
	r.Use(middleware.ErrorHandler())
	// An id path parameter that is not a uuid names no record: 404 here,
	// instead of a 500 from Postgres refusing it in whichever repository.
	r.Use(middleware.RejectMalformedIDs())

	v1 := r.Group("/api/v1")
	// Routes of a module the shop turned off answer 404 (RequireModule).
	moduleGate := appsettings.NewModuleGate(db, repositories.NewModuleRepo(db))
	v1.Use(middleware.JWT([]byte(cfg.JWTSecret)))

	iamSpec, err := genia.GetSpec()
	if err != nil {
		log.Fatalf("iam: load openapi spec: %v", err)
	}
	// Own sub-group (see pmsGroup below) so the iam-only spec validator
	// never applies to integrations/pms routes.
	iamGroup := v1.Group("")
	iamGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(iamSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	iam.Register(iamGroup, db)

	integrationsSpec, err := genintegrations.GetSpec()
	if err != nil {
		log.Fatalf("integrations: load openapi spec: %v", err)
	}
	// Own sub-group (see pmsGroup below) so the integrations-only spec
	// validator never applies to iam/pms routes.
	integrationsGroup := v1.Group("")
	integrationsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(integrationsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))

	outboxRepo := repositories.NewOutboxRepository(db)
	wooFactory := woocommerce.NewFactory()
	integrations.Register(integrationsGroup, r, db, outboxRepo, wooFactory, []byte(cfg.JWTSecret),
		cfg.IntegrationsEncryptionSecret, cfg.PublicAPIBaseURL, cfg.FrontendBaseURL, publishers.NewJetStreamPublisher(nc, js))

	// Own unauthenticated route, mounted on the root router like the
	// WooCommerce connect callback above -- see infrastructure/handlers/
	// webhooks's doc comment for why.
	webhookshandler.Register(r, db, repositories.NewConnectionRepo(db),
		publishers.NewJetStreamPublisher(nc, js), repositories.NewWebhookFallbackRepo(db), cfg.IntegrationsEncryptionSecret)

	shippingSpec, err := genshipping.GetSpec()
	if err != nil {
		log.Fatalf("shipping: load openapi spec: %v", err)
	}
	// Own sub-group so the shipping-only spec validator never applies to
	// iam/integrations/oms routes -- same reasoning as pmsGroup below.
	shippingGroup := v1.Group("")
	shippingGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(shippingSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	shippinghandler.Register(shippingGroup, db, cfg.IntegrationsEncryptionSecret, cfg.PublicAPIBaseURL)

	pmsSpec, err := genpms.GetSpec()
	if err != nil {
		log.Fatalf("pms: load openapi spec: %v", err)
	}
	// Own sub-group so the PMS-only spec validator never applies to
	// iam/integrations routes — scoping via v1.Use() directly would silently
	// depend on registration order (only routes registered *after* the Use
	// call would be affected), which is fragile and non-obvious to a future
	// reader reordering these calls.
	pmsGroup := v1.Group("")
	pmsGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleCatalog))
	pmsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(pmsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	fileStorage := buildFileStorage(cfg)
	pmshandler.Register(pmsGroup, db, fileStorage, outboxRepo)

	inventorySpec, err := geninventory.GetSpec()
	if err != nil {
		log.Fatalf("inventory: load openapi spec: %v", err)
	}
	// Own sub-group so the inventory-only spec validator never applies to
	// the other modules' routes — same reasoning as pmsGroup above.
	inventoryGroup := v1.Group("")
	inventoryGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(inventorySpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	inventoryhandler.Register(inventoryGroup, db, outboxRepo, fileStorage)

	settingsSpec, err := gensettings.GetSpec()
	if err != nil {
		log.Fatalf("settings: load openapi spec: %v", err)
	}
	// Own sub-group so the settings-only spec validator never applies to
	// the other modules' routes — same reasoning as pmsGroup above.
	settingsGroup := v1.Group("")
	settingsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(settingsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	// Tenant-wide settings: every role may read, only owners/admins change
	// them (customer_user is read-only -- see CLAUDE.md Auth & RBAC).
	settingsGroup.Use(middleware.RequireRoleForWrites(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	settingshandler.Register(settingsGroup, db, outboxRepo)

	collectionsSpec, err := gencollections.GetSpec()
	if err != nil {
		log.Fatalf("collections: load openapi spec: %v", err)
	}
	collectionsGroup := v1.Group("")
	collectionsGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleCatalog))
	collectionsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(collectionsSpec, &ginmiddleware.Options{SilenceServersWarning: true}))
	collectionshandler.Register(collectionsGroup, collectionshandler.NewHandler(collectionshandler.NewUseCases(db)))

	taxSpec, err := gentax.GetSpec()
	if err != nil {
		log.Fatalf("tax: load openapi spec: %v", err)
	}
	// Own sub-group so the tax-only spec validator never applies to the
	// other modules' routes — same reasoning as pmsGroup above.
	taxGroup := v1.Group("")
	taxGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(taxSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	taxhandler.Register(taxGroup, db)

	promotionsSpec, err := genpromotions.GetSpec()
	if err != nil {
		log.Fatalf("promotions: load openapi spec: %v", err)
	}
	// Own sub-group so the promotions-only spec validator never applies to
	// the other modules' routes — same reasoning as pmsGroup above.
	promotionsGroup := v1.Group("")
	promotionsGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleMarketing))
	promotionsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(promotionsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	promotionshandler.Register(promotionsGroup, db)

	couponsSpec, err := gencoupons.GetSpec()
	if err != nil {
		log.Fatalf("coupons: load openapi spec: %v", err)
	}
	// Own sub-group so the coupons-only spec validator never applies to
	// the other modules' routes — same reasoning as pmsGroup above.
	couponsGroup := v1.Group("")
	couponsGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleMarketing))
	couponsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(couponsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	couponshandler.Register(couponsGroup, db)

	fxSpec, err := genfx.GetSpec()
	if err != nil {
		log.Fatalf("fx: load openapi spec: %v", err)
	}
	// Own sub-group so the fx-only spec validator never applies to the
	// other modules' routes — same reasoning as pmsGroup above.
	fxGroup := v1.Group("")
	fxGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(fxSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	fxhandler.Register(fxGroup, db)

	reviewsSpec, err := genreviews.GetSpec()
	if err != nil {
		log.Fatalf("reviews: load openapi spec: %v", err)
	}
	// Own sub-group so the reviews-only spec validator never applies to
	// the other modules' routes — same reasoning as pmsGroup above.
	reviewsGroup := v1.Group("")
	reviewsGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleMarketing))
	reviewsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(reviewsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	reviewshandler.Register(reviewsGroup, db)

	whatsappSpec, err := genwhatsapp.GetSpec()
	if err != nil {
		log.Fatalf("whatsapp: load openapi spec: %v", err)
	}
	// Own sub-group so the whatsapp-only spec validator never applies to
	// the other modules' routes — same reasoning as pmsGroup above.
	whatsappGroup := v1.Group("")
	whatsappGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(whatsappSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	whatsapphandler.Register(whatsappGroup, db)

	messagecenterSpec, err := genmessagecenter.GetSpec()
	if err != nil {
		log.Fatalf("messagecenter: load openapi spec: %v", err)
	}
	// Own sub-group so the messagecenter-only spec validator never applies
	// to the other modules' routes — same reasoning as pmsGroup above.
	messagecenterGroup := v1.Group("")
	messagecenterGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(messagecenterSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	messagecenterhandler.Register(messagecenterGroup, db, fileStorage)

	emailintegrationSpec, err := genemailintegration.GetSpec()
	if err != nil {
		log.Fatalf("emailintegration: load openapi spec: %v", err)
	}
	// Own sub-group so the emailintegration-only spec validator never
	// applies to the other modules' routes — same reasoning as pmsGroup
	// above. Kept as its own small module rather than folded into
	// api/integrations' already large composed handler -- see
	// api/emailintegration/openapi.yaml's doc comment.
	emailintegrationGroup := v1.Group("")
	emailintegrationGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(emailintegrationSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	emailintegrationhandler.Register(emailintegrationGroup, db, outboxRepo, cfg.IntegrationsEncryptionSecret)

	routeplannerSpec, err := genrouteplanner.GetSpec()
	if err != nil {
		log.Fatalf("routeplanner: load openapi spec: %v", err)
	}
	// The shop's route planner (OpenRouteService) on the Integrations
	// page: owners and admins only, own spec validator (like
	// emailintegration above).
	routeplannerGroup := v1.Group("")
	routeplannerGroup.Use(middleware.RequireRole(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	routeplannerGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(routeplannerSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	routeplannerhandler.Register(routeplannerGroup, db, outboxRepo, cfg.IntegrationsEncryptionSecret)

	weightportionsSpec, err := genweightportions.GetSpec()
	if err != nil {
		log.Fatalf("weightportions: load openapi spec: %v", err)
	}
	// Own sub-group so the weightportions-only spec validator never applies
	// to the other modules' routes — same reasoning as pmsGroup above.
	weightportionsGroup := v1.Group("")
	weightportionsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(weightportionsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	weightportionshandler.Register(weightportionsGroup, db, outboxRepo)

	stockexpirySpec, err := genstockexpiry.GetSpec()
	if err != nil {
		log.Fatalf("stockexpiry: load openapi spec: %v", err)
	}
	// Own sub-group so the stockexpiry-only spec validator never applies
	// to the other modules' routes — same reasoning as pmsGroup above.
	// No RequireRole, like inventory: any authenticated role can work the
	// close-to-expiry list.
	stockexpiryGroup := v1.Group("")
	stockexpiryGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(stockexpirySpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	stockexpiryhandler.Register(stockexpiryGroup, db, outboxRepo)

	bolconfirmationsSpec, err := genbolconfirmations.GetSpec()
	if err != nil {
		log.Fatalf("bolconfirmations: load openapi spec: %v", err)
	}
	// Own sub-group so the bolconfirmations-only spec validator never
	// applies to the other modules' routes — same reasoning as pmsGroup
	// above. Read-only, no RequireRole: any authenticated role may see an
	// order's Bol confirmation status; tenant RLS is the isolation boundary.
	bolconfirmationsGroup := v1.Group("")
	bolconfirmationsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(bolconfirmationsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	bolconfirmationshandler.Register(bolconfirmationsGroup, db)

	orderpaymentsSpec, err := genorderpayments.GetSpec()
	if err != nil {
		log.Fatalf("orderpayments: load openapi spec: %v", err)
	}
	// Own sub-group so the orderpayments-only spec validator never applies
	// to the other modules' routes — same reasoning as pmsGroup above.
	orderpaymentsGroup := v1.Group("")
	// It rewrites orders' payment info -- not for read-only customer_user.
	orderpaymentsGroup.Use(middleware.RequireRole(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	orderpaymentsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(orderpaymentsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	orderpaymentshandler.Register(orderpaymentsGroup, db, wooFactory, cfg.IntegrationsEncryptionSecret)

	reportsSpec, err := genreports.GetSpec()
	if err != nil {
		log.Fatalf("reports: load openapi spec: %v", err)
	}
	// Own sub-group so the reports-only spec validator never applies to
	// the other modules' routes — same reasoning as pmsGroup above.
	reportsGroup := v1.Group("")
	reportsGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleReports))
	reportsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(reportsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	reportshandler.Register(reportsGroup, db)

	notificationsSpec, err := gennotifications.GetSpec()
	if err != nil {
		log.Fatalf("notifications: load openapi spec: %v", err)
	}
	// Own sub-group so the notifications-only spec validator never applies
	// to the other modules' routes — same reasoning as pmsGroup above.
	notificationsGroup := v1.Group("")
	notificationsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(notificationsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	notificationshandler.Register(notificationsGroup, db)

	schedulerSpec, err := genscheduler.GetSpec()
	if err != nil {
		log.Fatalf("scheduler: load openapi spec: %v", err)
	}
	// Own sub-group, gated to super_admin: every route here is a
	// cross-tenant platform-operational view/action (see
	// api/scheduler/openapi.yaml's doc), not tenant self-service settings.
	schedulerGroup := v1.Group("")
	schedulerGroup.Use(middleware.RequireRole(middleware.RoleSuperAdmin))
	schedulerGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(schedulerSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	schedulerhandler.Register(schedulerGroup, db)

	// Dead-letter admin (COM-14): super_admin only, spec-validated -- both
	// applied inside Register. Reads the DLQ streams by sequence, never
	// through a consumer, so the API process consumes nothing.
	jsAPI, err := jetstream.New(nc)
	if err != nil {
		log.Fatalf("deadletters: jetstream: %v", err)
	}
	if err := deadlettershandler.Register(v1, db, jsAPI, outboxRepo); err != nil {
		log.Fatalf("deadletters: %v", err)
	}

	// Admin AI assistant: admin roles and the assistant-only spec validator
	// are applied inside Register. The API only queues and reads requests;
	// the scheduler process runs the model on them.
	// Bookkeeping: VAT codes come with Invoices.
	bookkeepingSpec, err := genbookkeeping.GetSpec()
	if err != nil {
		log.Fatalf("bookkeeping: load openapi spec: %v", err)
	}
	bookkeepingGroup := v1.Group("")
	bookkeepingGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(bookkeepingSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	bookkeepinghandler.Register(bookkeepingGroup, db)

	// Sales invoices come with Invoices.
	invoicesSpec, err := geninvoices.GetSpec()
	if err != nil {
		log.Fatalf("invoices: load openapi spec: %v", err)
	}
	invoicesGroup := v1.Group("")
	invoicesGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(invoicesSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	invoicesGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleInvoices))
	// Invoices and quotes print as PDFs and go out by email as the shop.
	var documentsPlatformEmail messaging.Client = dochttp.NoEmail{}
	if cfg.SMTPHost != "" {
		documentsPlatformEmail = smtp.NewClient(smtp.Config{
			Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, From: cfg.SMTPFrom,
		})
	}
	documentsService := dochttp.NewService(db, outboxRepo, dochttp.NewMailer(db, cfg.IntegrationsEncryptionSecret, documentsPlatformEmail), cfg.FrontendBaseURL).
		WithQuoteOrders(quoteshandler.NewConvertUseCase(db, outboxRepo))
	invoicehandler.Register(invoicesGroup, db, outboxRepo, documentsService, fileStorage)

	// Incoming documents come with Financial.
	incomingSpec, err := genincoming.GetSpec()
	if err != nil {
		log.Fatalf("incoming: load openapi spec: %v", err)
	}
	incomingGroup := v1.Group("")
	incomingGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(incomingSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	incomingGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleFinancial))
	incominghandler.Register(incomingGroup, db, outboxRepo, fileStorage, ocrclient.New(cfg.OCRURL))

	// Financial accounts and their transactions come with Financial.
	bankSpec, err := genbank.GetSpec()
	if err != nil {
		log.Fatalf("bank: load openapi spec: %v", err)
	}
	bankGroup := v1.Group("")
	bankGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(bankSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	bankGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleFinancial))
	bankhandler.Register(bankGroup, db, outboxRepo, bankfeeds.New(cfg.IntegrationsEncryptionSecret, cfg.FrontendBaseURL))

	// The mailbox incoming documents come in by, with Financial too.
	emailinSpec, err := genemailin.GetSpec()
	if err != nil {
		log.Fatalf("emailin: load openapi spec: %v", err)
	}
	emailinGroup := v1.Group("")
	emailinGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(emailinSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	emailinGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleFinancial))
	emailinhandler.Register(emailinGroup, db, outboxRepo, emailininfra.IMAP{}, cfg.IntegrationsEncryptionSecret)

	// Document layouts: how invoices and quotes look; a setting, not gated.
	layoutsSpec, err := genlayouts.GetSpec()
	if err != nil {
		log.Fatalf("layouts: load openapi spec: %v", err)
	}
	layoutsGroup := v1.Group("")
	layoutsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(layoutsSpec, &ginmiddleware.Options{SilenceServersWarning: true}))
	layoutshandler.Register(layoutsGroup, db, outboxRepo, documentsService)

	// Sender identities: the trading names documents go out as; a
	// setting, not gated. Anyone reads them (to pick one); owners and
	// admins change them.
	sendersSpec, err := gensenders.GetSpec()
	if err != nil {
		log.Fatalf("senders: load openapi spec: %v", err)
	}
	sendersGroup := v1.Group("")
	sendersGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(sendersSpec, &ginmiddleware.Options{SilenceServersWarning: true}))
	sendersGroup.Use(middleware.RequireRoleForWrites(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	sendershandler.Register(sendersGroup, db, outboxRepo)

	// Payment methods: what each code a shop's orders carry is called and
	// where its money goes; a setting, not gated. Anyone reads them;
	// owners and admins change them.
	paymentMethodsSpec, err := genpaymentmethods.GetSpec()
	if err != nil {
		log.Fatalf("paymentmethods: load openapi spec: %v", err)
	}
	paymentMethodsGroup := v1.Group("")
	paymentMethodsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(paymentMethodsSpec, &ginmiddleware.Options{SilenceServersWarning: true}))
	paymentMethodsGroup.Use(middleware.RequireRoleForWrites(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	paymentmethodshandler.Register(paymentMethodsGroup, db, outboxRepo)

	// Custom fields: a shop's own extra fields on its records; a setting,
	// not gated as a whole. Owners and admins keep the fields (checked per
	// use case); a record's values follow the module of its kind.
	customFieldsSpec, err := gencustomfields.GetSpec()
	if err != nil {
		log.Fatalf("customfields: load openapi spec: %v", err)
	}
	customFieldsGroup := v1.Group("")
	customFieldsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(customFieldsSpec, &ginmiddleware.Options{SilenceServersWarning: true}))
	customfieldshandler.Register(customFieldsGroup, db, outboxRepo, moduleGate)

	// Company lookups: VIES VAT number checks and KVK searches, off until
	// an owner or admin switches them on (who may is checked per use
	// case: anyone signed in uses them once on).
	lookupsSpec, err := genlookups.GetSpec()
	if err != nil {
		log.Fatalf("lookups: load openapi spec: %v", err)
	}
	lookupsGroup := v1.Group("")
	lookupsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(lookupsSpec, &ginmiddleware.Options{SilenceServersWarning: true}))
	lookupshandler.Register(lookupsGroup, db, outboxRepo, cfg.IntegrationsEncryptionSecret)

	// The first-run set-up checklist on Today, for owners and admins (the
	// use case checks the role; no module gate: it spans them all).
	setupSpec, err := gensetup.GetSpec()
	if err != nil {
		log.Fatalf("setup: load openapi spec: %v", err)
	}
	setupGroup := v1.Group("")
	setupGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(setupSpec, &ginmiddleware.Options{SilenceServersWarning: true}))
	setuphandler.Register(setupGroup, db, outboxRepo)

	// Invoice workflows: payment terms and texts, with Invoices.
	workflowsSpec, err := genworkflows.GetSpec()
	if err != nil {
		log.Fatalf("workflows: load openapi spec: %v", err)
	}
	workflowsGroup := v1.Group("")
	workflowsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(workflowsSpec, &ginmiddleware.Options{SilenceServersWarning: true}))
	workflowsGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleInvoices))
	workflowshandler.Register(workflowsGroup, db, outboxRepo, documentsService)

	// The chart of accounts comes with Financial.
	ledgerSpec, err := genledger.GetSpec()
	if err != nil {
		log.Fatalf("ledger: load openapi spec: %v", err)
	}
	ledgerGroup := v1.Group("")
	ledgerGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(ledgerSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	ledgerGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleFinancial))
	// Every role may read the chart; only owners/admins set it up or edit it.
	ledgerGroup.Use(middleware.RequireRoleForWrites(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	bookkeepinghandler.RegisterLedger(ledgerGroup, db, outboxRepo)

	// The journal -- entries, the opening balance, account lines and the
	// trial balance -- comes with Financial too.
	journalSpec, err := genjournal.GetSpec()
	if err != nil {
		log.Fatalf("journal: load openapi spec: %v", err)
	}
	journalGroup := v1.Group("")
	journalGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(journalSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	journalGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleFinancial))
	journalhandler.Register(journalGroup, db, outboxRepo)

	// VAT returns, the EU sales listing and OSS come with Financial too.
	vatSpec, err := genvatreturn.GetSpec()
	if err != nil {
		log.Fatalf("vatreturn: load openapi spec: %v", err)
	}
	vatGroup := v1.Group("")
	vatGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(vatSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	vatGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleFinancial))
	vatreturnhandler.Register(vatGroup, db, outboxRepo)

	// The bookkeeping reports -- balance sheet, profit and loss, ageing
	// and the XAF audit file -- come with Financial too.
	statementsSpec, err := genstatements.GetSpec()
	if err != nil {
		log.Fatalf("statements: load openapi spec: %v", err)
	}
	statementsGroup := v1.Group("")
	statementsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(statementsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	statementsGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleFinancial))
	statementshandler.Register(statementsGroup, db, outboxRepo)

	// Fixed assets come with Financial too.
	assetsSpec, err := genassets.GetSpec()
	if err != nil {
		log.Fatalf("assets: load openapi spec: %v", err)
	}
	assetsGroup := v1.Group("")
	assetsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(assetsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	assetsGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleFinancial))
	assetshandler.Register(assetsGroup, db, outboxRepo)

	// The one-off import from Moneybird books into the shop's own books,
	// so it comes with Financial too.
	mbimportSpec, err := genmbimport.GetSpec()
	if err != nil {
		log.Fatalf("mbimport: load openapi spec: %v", err)
	}
	mbimportGroup := v1.Group("")
	mbimportGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(mbimportSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	mbimportGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleFinancial))
	mbimporthandler.Register(mbimportGroup, db, outboxRepo, fileStorage, cfg.IntegrationsEncryptionSecret)

	assistantGroup := v1.Group("")
	assistantGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleAssistant))
	if err := assistanthandler.Register(assistantGroup, db, outboxRepo, cfg.IntegrationsEncryptionSecret); err != nil {
		log.Fatalf("assistant: %v", err)
	}

	suppliersSpec, err := gensuppliers.GetSpec()
	if err != nil {
		log.Fatalf("suppliers: load openapi spec: %v", err)
	}
	// Own sub-group so the suppliers-only spec validator never applies to
	// the other modules' routes — same reasoning as pmsGroup above.
	suppliersGroup := v1.Group("")
	suppliersGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleContacts))
	suppliersGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(suppliersSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	supplierhandler.Register(suppliersGroup, db)

	customersSpec, err := gencustomers.GetSpec()
	if err != nil {
		log.Fatalf("customers: load openapi spec: %v", err)
	}
	// Own sub-group so the customers-only spec validator never applies to
	// the other modules' routes — same reasoning as pmsGroup above.
	customersGroup := v1.Group("")
	customersGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleContacts))
	customersGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(customersSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	customershandler.Register(customersGroup, db)

	dashboardSpec, err := gendashboard.GetSpec()
	if err != nil {
		log.Fatalf("dashboard: load openapi spec: %v", err)
	}
	// Own sub-group so the dashboard-only spec validator never applies to
	// the other modules' routes — same reasoning as pmsGroup above.
	// Read-only, no RequireRole -- any authenticated role can view their
	// own tenant's summary figures.
	dashboardGroup := v1.Group("")
	dashboardGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(dashboardSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	dashboardhandler.Register(dashboardGroup, db)

	searchSpec, err := gensearch.GetSpec()
	if err != nil {
		log.Fatalf("search: load openapi spec: %v", err)
	}
	// Own sub-group so the search-only spec validator never applies to the
	// other modules' routes — same reasoning as pmsGroup above. Read-only,
	// no RequireRole -- same "tenant RLS is the isolation boundary" call as
	// dashboardGroup above; global search has no fine-grained per-entity
	// RBAC in this codebase to gate on yet (see CLAUDE.md's documented but
	// unimplemented user_permissions convention).
	searchGroup := v1.Group("")
	searchGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(searchSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	searchhandler.Register(searchGroup, db)

	omsSpec, err := genoms.GetSpec()
	if err != nil {
		log.Fatalf("oms: load openapi spec: %v", err)
	}
	// Own sub-group so the oms-only spec validator never applies to the
	// other modules' routes — same reasoning as pmsGroup above. Read-only
	// (list/get sales orders) -- the write side is api/pos, not here, see
	// api/oms/generate.go's doc comment.
	omsGroup := v1.Group("")
	omsGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleSales))
	omsGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(omsSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	omshandler.Register(omsGroup, db, cfg.IntegrationsEncryptionSecret, documentsService)

	procurementSpec, err := genprocurement.GetSpec()
	if err != nil {
		log.Fatalf("procurement: load openapi spec: %v", err)
	}
	// Own sub-group so the procurement-only spec validator never applies to
	// the other modules' routes — same reasoning as pmsGroup above.
	procurementGroup := v1.Group("")
	procurementGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleBuying))
	procurementGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(procurementSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	procurementhandler.Register(procurementGroup, db, fileStorage)

	purchaseplanningSpec, err := genpurchaseplanning.GetSpec()
	if err != nil {
		log.Fatalf("purchaseplanning: load openapi spec: %v", err)
	}
	// Own sub-group so the purchaseplanning-only spec validator never
	// applies to the other modules' routes — same reasoning as pmsGroup above.
	purchaseplanningGroup := v1.Group("")
	purchaseplanningGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleBuying))
	// Every role may see the plan; only owners/admins turn it into POs.
	purchaseplanningGroup.Use(middleware.RequireRoleForWrites(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	purchaseplanningGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(purchaseplanningSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	purchaseplanninghandler.Register(purchaseplanningGroup, db, outboxRepo)

	scanningSpec, err := genscanning.GetSpec()
	if err != nil {
		log.Fatalf("scanning: load openapi spec: %v", err)
	}
	// Authenticated (JWT via v1) but deliberately NOT admin-restricted --
	// see api/scanning/generate.go's doc comment: any authenticated role
	// should be able to pair their own scanner.
	scanningGroup := v1.Group("")
	scanningGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(scanningSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	scanninghandler.Register(scanningGroup, db, []byte(cfg.JWTSecret))

	// Scanner claim is the one genuinely public, unauthenticated route in
	// this API -- mounted on its own /api/v1 group with no JWT middleware,
	// same reasoning as the /api/v1/uploads static mount below (both need
	// to be reachable before any token exists). See
	// api/scannerauth/generate.go's doc comment.
	scannerauthSpec, err := genscannerauth.GetSpec()
	if err != nil {
		log.Fatalf("scannerauth: load openapi spec: %v", err)
	}
	scannerauthGroup := r.Group("/api/v1")
	scannerauthGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(scannerauthSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	scannerauthhandler.Register(scannerauthGroup, db, []byte(cfg.JWTSecret))

	// Storefront API (cart recommendations first) -- authenticated by a
	// per-connection storefront key, not the human JWT (the shopper's
	// browser never has a CommerceOS session), so it's its own /api/v1
	// group with no JWT middleware, same reasoning as scannerauthGroup
	// above. See api/storefront/generate.go's doc comment.
	storefrontSpec, err := genstorefront.GetSpec()
	if err != nil {
		log.Fatalf("storefront: load openapi spec: %v", err)
	}
	storefrontGroup := r.Group("/api/v1")
	storefrontGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(storefrontSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	var emailClient messaging.Client = noop.Client{}
	if cfg.SMTPHost != "" {
		emailClient = smtp.NewClient(smtp.Config{
			Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, From: cfg.SMTPFrom,
		})
	}
	storefronthandler.Register(storefrontGroup, db, cfg.IntegrationsEncryptionSecret, cfg.FrontendBaseURL, cfg.StorefrontPublicURL, emailClient)

	// Storefront themes (api/theme): the admin library sits behind the JWT
	// like every other admin route; the storefront-hosted editor and the
	// public storefront reads authenticate their own bearer credential
	// (edit session / channel storefront key), so they get a JWT-free group.
	newsletterSpec, err := gennewsletter.GetSpec()
	if err != nil {
		log.Fatalf("newsletter: load openapi spec: %v", err)
	}
	newsletterGroup := v1.Group("")
	newsletterGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleMarketing))
	newsletterGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(newsletterSpec, &ginmiddleware.Options{SilenceServersWarning: true}))
	newsletterhandler.Register(newsletterGroup, newsletterhandler.NewHandler(newsletterhandler.NewUseCases(
		newsletterhandler.NewDeps(db, cfg.IntegrationsEncryptionSecret, emailClient, cfg.StorefrontPublicURL))))

	supplierissuesSpec, err := gensupplierissues.GetSpec()
	if err != nil {
		log.Fatalf("supplierissues: load openapi spec: %v", err)
	}
	// Own sub-group so the supplierissues-only spec validator never applies
	// to the other modules' routes — same reasoning as pmsGroup above. No
	// RequireRole, like procurement: any authenticated role works purchase
	// orders.
	supplierissuesGroup := v1.Group("")
	supplierissuesGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleBuying))
	supplierissuesGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(supplierissuesSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	supplierissueshandler.Register(supplierissuesGroup, db, outboxRepo, cfg.IntegrationsEncryptionSecret, emailClient)

	deliveriesSpec, err := gendeliveries.GetSpec()
	if err != nil {
		log.Fatalf("deliveries: load openapi spec: %v", err)
	}
	// Own sub-group so the deliveries-only spec validator never applies to
	// the other modules' routes. Any authenticated role reads; the use
	// cases guard what only an owner or admin may change.
	deliveriesGroup := v1.Group("")
	deliveriesGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleDeliveries))
	deliveriesGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(deliveriesSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	deliverieshandler.Register(deliveriesGroup, db, outboxRepo, cfg.IntegrationsEncryptionSecret, fileStorage)

	shippingSetupSpec, err := genshippingsetup.GetSpec()
	if err != nil {
		log.Fatalf("shippingsetup: load openapi spec: %v", err)
	}
	// The Shipping module's setup (carriers, providers, method mappings):
	// its own group so the whole module answers 404 MODULE_OFF while off,
	// without touching label creation on shippingGroup.
	shippingSetupGroup := v1.Group("")
	shippingSetupGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleShipping))
	shippingSetupGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(shippingSetupSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	shippingsetuphandler.Register(shippingSetupGroup, db, outboxRepo)

	handoverSpec, err := genhandover.GetSpec()
	if err != nil {
		log.Fatalf("handover: load openapi spec: %v", err)
	}
	// Handing packed orders over to a courier or a carrier: part of the
	// Shipping module, open to everyone who may pack.
	handoverGroup := v1.Group("")
	handoverGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleShipping))
	handoverGroup.Use(middleware.RequireRole(handoverhandler.StaffRoles...))
	handoverGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(handoverSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	handoverhandler.Register(handoverGroup, db, outboxRepo)

	quotesSpec, err := genquotes.GetSpec()
	if err != nil {
		log.Fatalf("quotes: load openapi spec: %v", err)
	}
	// Own sub-group so the quotes-only spec validator never applies to the
	// other modules' routes. No RequireRole: every authenticated role may
	// work quotes for now (owner's call, 2026-10-23).
	quotesGroup := v1.Group("")
	quotesGroup.Use(middleware.RequireModule(moduleGate, settingsDomain.ModuleSales))
	quotesGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(quotesSpec, &ginmiddleware.Options{
		SilenceServersWarning: true,
	}))
	quoteshandler.Register(quotesGroup, db, outboxRepo, documentsService)

	// The page where a customer answers a quote online is public, like
	// the scanner claim: the link's token is its only credential, so it
	// gets its own /api/v1 group without the JWT, rate limited per IP.
	quoteonlineSpec, err := genquoteonline.GetSpec()
	if err != nil {
		log.Fatalf("quoteonline: load openapi spec: %v", err)
	}
	quoteonlineGroup := r.Group("/api/v1")
	quoteonlineGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(quoteonlineSpec, &ginmiddleware.Options{SilenceServersWarning: true}))
	quoteonlinehandler.Register(quoteonlineGroup, documentsService, middleware.NewIPRateLimiter(quoteAnswerRequests, time.Minute))

	themeSpec, err := gentheme.GetSpec()
	if err != nil {
		log.Fatalf("theme: load openapi spec: %v", err)
	}
	themeUseCases, err := themehandler.NewUseCases(db, fileStorage)
	if err != nil {
		log.Fatalf("theme: %v", err)
	}
	themeHandler := themehandler.NewHandler(themeUseCases)
	themeValidator := ginmiddleware.OapiRequestValidatorWithOptions(themeSpec, &ginmiddleware.Options{SilenceServersWarning: true})
	themeAdminGroup := v1.Group("")
	themeAdminGroup.Use(themeValidator)
	themehandler.RegisterAdmin(themeAdminGroup, themeHandler)
	themePublicGroup := r.Group("/api/v1")
	themePublicGroup.Use(themeValidator)
	themehandler.RegisterPublic(themePublicGroup, themeHandler)

	// POS desktop integration -- authenticated by the caller's lm2 license
	// directly (middleware.POSLicense), never the human JWT, so it's its
	// own /api/v1 group with no JWT middleware, same reasoning as
	// scannerauthGroup above. Only mounted when LM2_LICENSE_PUBLIC_KEY_URL
	// is configured -- see Config.LM2LicensePublicKeyURL's doc comment.
	if cfg.LM2LicensePublicKeyURL == "" {
		log.Printf("pos: LM2_LICENSE_PUBLIC_KEY_URL not set, /pos/* routes not mounted")
	} else {
		posSpec, err := genpos.GetSpec()
		if err != nil {
			log.Fatalf("pos: load openapi spec: %v", err)
		}
		licenseVerifier := lm2license.NewTokenService(lm2license.NewHTTPPublicKeyFetcher(cfg.LM2LicensePublicKeyURL))
		posGroup := r.Group("/api/v1")
		// Logs every /pos/* request's method/path/body before anything
		// else runs, so a request that fails license auth or OpenAPI
		// validation still shows up in the log -- useful for debugging a
		// POS client sending a bad request, not just successful ones.
		posGroup.Use(middleware.RequestBodyLogger())
		posGroup.Use(middleware.POSLicense(licenseVerifier))
		posGroup.Use(ginmiddleware.OapiRequestValidatorWithOptions(posSpec, &ginmiddleware.Options{
			SilenceServersWarning: true,
		}))
		poshandler.Register(posGroup, db)
	}

	// Uploaded product images — public, unauthenticated (product images are
	// meant to be publicly viewable, same as any storefront/CDN asset).
	// Mounted on the root router, not v1 (which has JWT middleware), and
	// matches the URL infrastructure/storage.LocalStorage builds. Only
	// needed for the local driver — S3/MinIO serves objects directly from
	// the bucket at S3PublicBaseURL.
	if cfg.StorageDriver == "local" {
		r.Static("/api/v1/uploads", cfg.MediaUploadDir)
	}

	addr := fmt.Sprintf(":%s", cfg.HTTPPort)
	log.Printf("api listening on %s", addr)
	if err := r.Run(addr); err != nil {
		log.Fatalf("run: %v", err)
	}
}
