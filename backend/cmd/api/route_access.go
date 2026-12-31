package main

import (
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// routeAccess is the one place that says who may change state through
// which route (issue #170). middleware.RoleGuard applies it to every route
// behind the JWT: reads are open to every role, every write not listed
// below is owner/admin only, and a customer_user (read-only by default)
// may make such a write only while holding its rule (see
// middleware.RouteAccess.Rule) through one of their groups.
//
// route_access_test.go walks every registered route: a new write route
// fails the test until its first path segment has a system here, and a
// route outside the JWT fails until it is listed in publicWrites.
var routeAccess = middleware.RouteAccess{
	Systems: map[string]middleware.System{
		// Products and the catalogue.
		"pms":         {Name: "pms", Namespace: true},
		"collections": {Name: "pms"},

		// Sales: orders, quotes, invoices and what goes out with them.
		"sales-orders":                {Name: "oms"},
		"sales-order-drafts":          {Name: "oms"},
		"sales-order-backfills":       {Name: "oms"},
		"quotes":                      {Name: "oms"},
		"invoices":                    {Name: "oms"},
		"recurring-invoices":          {Name: "oms"},
		"invoice-workflows":           {Name: "oms"},
		"order-invoice-rules":         {Name: "oms"},
		"order-invoice-rule-settings": {Name: "oms"},
		"sent-emails":                 {Name: "oms"},
		"sent-email-settings":         {Name: "oms"},
		"sales-order-refund-settings": {Name: "oms"},
		"woocommerce-refund-methods":  {Name: "oms"},
		"read-receipt-settings":       {Name: "oms"},
		"file-links":                  {Name: "oms"},

		// Warehouse.
		"inventory":        {Name: "wms", Namespace: true},
		"picking-sessions": {Name: "wms"},
		"packing-sessions": {Name: "wms"},
		"handovers":        {Name: "wms"},

		// Buying.
		"procurement": {Name: "buying", Namespace: true},

		// Contacts.
		"customers":           {Name: "contacts"},
		"suppliers":           {Name: "contacts"},
		"custom-field-values": {Name: "contacts"},

		// Shipping and own deliveries.
		"shipping":   {Name: "shipping", Namespace: true},
		"deliveries": {Name: "deliveries", Namespace: true},

		// Books, bank, VAT and incoming documents.
		"bank-accounts":            {Name: "finance"},
		"bank-connection-settings": {Name: "finance"},
		"bank-connections":         {Name: "finance"},
		"bank-imports":             {Name: "finance"},
		"bank-match-proposals":     {Name: "finance"},
		"bank-payment-duplicates":  {Name: "finance"},
		"bank-rules":               {Name: "finance"},
		"bank-transactions":        {Name: "finance"},
		"suspense-account":         {Name: "finance"},
		"legal-form":               {Name: "finance"},
		"partners":                 {Name: "finance"},
		"waiting-payments":         {Name: "finance"},
		"automation-rules":         {Name: "finance"},
		"payment-batches":          {Name: "finance"},
		"books-start":              {Name: "finance"},
		"chart":                    {Name: "finance"},
		"financial-years":          {Name: "finance"},
		"fiscal-year-start":        {Name: "finance"},
		"fixed-asset-accounts":     {Name: "finance"},
		"fixed-assets":             {Name: "finance"},
		"journal-entries":          {Name: "finance"},
		"ledger-accounts":          {Name: "finance"},
		"ledger-roles":             {Name: "finance"},
		"opening-balance":          {Name: "finance"},
		"posting-catch-up":         {Name: "finance"},
		"posting-problems":         {Name: "finance"},
		"stock-books":              {Name: "finance"},
		"oss":                      {Name: "finance"},
		"vat-codes":                {Name: "finance"},
		"vat-frequency":            {Name: "finance"},
		"vat-returns":              {Name: "finance"},
		"vat-checks":               {Name: "finance"},
		"tax":                      {Name: "finance", Namespace: true},
		"fx":                       {Name: "finance", Namespace: true},
		"incoming-documents":       {Name: "finance"},
		"incoming-mailbox":         {Name: "finance"},
		"moneybird-import":         {Name: "finance"},

		// Marketing.
		"promotions": {Name: "marketing"},
		"coupons":    {Name: "marketing"},
		"reviews":    {Name: "marketing"},
		"newsletter": {Name: "marketing", Namespace: true},

		// Messages.
		"message-templates": {Name: "messages"},
		"tracking-settings": {Name: "messages"},
		"email-look":        {Name: "messages"},
		"notifications":     {Name: "messages"},
		"whatsapp":          {Name: "messages", Namespace: true},

		// Settings.
		"settings":          {Name: "settings", Namespace: true},
		"sender-identities": {Name: "settings"},
		"payment-methods":   {Name: "settings"},
		"document-layouts":  {Name: "settings"},
		"custom-fields":     {Name: "settings"},
		"lookup-settings":   {Name: "settings"},
		"setup-checklist":   {Name: "settings"},

		// Integrations, users, the assistant, the storefront and the
		// platform.
		"integrations": {Name: "integrations", Namespace: true},
		"iam":          {Name: "iam", Namespace: true},
		"assistant":    {Name: "assistant", Namespace: true},
		"theme":        {Name: "storefront", Namespace: true},
		"admin":        {Name: "platform", Namespace: true},
		"scheduler":    {Name: "platform", Namespace: true},
	},

	// What every signed-in role may write (owner's decisions on #170,
	// 2026-12-18): the warehouse floor -- scanning, picking, packing
	// (labels from packing included), receiving goods and handing packages
	// over -- plus marking notifications read and working quotes.
	Staff: []string{
		// Pairing one's own scanner.
		"POST /api/v1/iam/scanner-pairing",
		"POST /api/v1/iam/scanner-pairing/claim-token",
		"POST /api/v1/iam/scanner-pairing/refresh",
		// Connecting one's own phone (the /mobile-login page) and signing
		// it out; the use case lets a plain user revoke only their own.
		"POST /api/v1/iam/devices/authorizations",
		"DELETE /api/v1/iam/devices/:id",

		// Picking.
		"POST /api/v1/sales-orders/:id/picking",
		"POST /api/v1/sales-orders/:id/mark-picked",
		"POST /api/v1/picking-sessions/:id/scan",
		"POST /api/v1/picking-sessions/:id/resolve-scan",
		"DELETE /api/v1/picking-sessions/:id/scans/:scanId",
		"POST /api/v1/picking-sessions/:id/pause",
		"POST /api/v1/picking-sessions/:id/complete",
		"POST /api/v1/picking-sessions/:id/release",
		"POST /api/v1/picking-sessions/:id/reset",
		"POST /api/v1/picking-sessions/:id/take-over",
		"POST /api/v1/picking-sessions/:id/touch",

		// Packing, and the labels printed while packing.
		"POST /api/v1/sales-orders/:id/packing",
		"POST /api/v1/packing-sessions/:id/scan",
		"POST /api/v1/packing-sessions/:id/resolve-scan",
		"DELETE /api/v1/packing-sessions/:id/scans/:scanId",
		"POST /api/v1/packing-sessions/:id/substitute-batch",
		"POST /api/v1/packing-sessions/:id/complete",
		"POST /api/v1/packing-sessions/:id/release",
		"POST /api/v1/packing-sessions/:id/reset",
		"POST /api/v1/packing-sessions/:id/take-over",
		"POST /api/v1/packing-sessions/:id/touch",
		// A refund while packing: its use case still asks a customer_user
		// for the oms.line_item.refund rule.
		"POST /api/v1/packing-sessions/:id/refund",
		"POST /api/v1/shipping/shipments",
		"POST /api/v1/shipping/shipments/:shipmentId/cancel",
		"POST /api/v1/shipping/sales-orders/:salesOrderId/own-delivery-label",

		// Receiving goods: booking a purchase order in by scanning.
		"POST /api/v1/procurement/purchase-orders/:id/booking",
		"POST /api/v1/procurement/bookings/:id/scan",
		"POST /api/v1/procurement/bookings/:id/resolve-scan",
		"DELETE /api/v1/procurement/bookings/:id/scans/:scanId",
		"POST /api/v1/procurement/bookings/:id/pause",
		"POST /api/v1/procurement/bookings/:id/complete",
		"POST /api/v1/procurement/receiving-records/:id/complete",
		"POST /api/v1/procurement/receiving-records/:id/line-items/:lineItemId/damaged",
		"POST /api/v1/inventory/skus/:skuId/receive",

		// Handing packed orders over to a courier or a carrier.
		"POST /api/v1/handovers",
		"POST /api/v1/handovers/scan",

		// Notifications.
		"POST /api/v1/notifications/:id/read",
		"POST /api/v1/notifications/read-all",

		// Quotes: every role works them, as before the guard.
		"POST /api/v1/quotes",
		"PUT /api/v1/quotes/:id",
		"DELETE /api/v1/quotes/:id",
		"POST /api/v1/quotes/:id/finalise",
		"POST /api/v1/quotes/:id/sales-orders",
		"POST /api/v1/quotes/:id/send",
		"PUT /api/v1/quotes/:id/sender-identity",
		"DELETE /api/v1/quotes/:id/sends/:sendId",
		"POST /api/v1/quotes/:id/shop-signature",
		"POST /api/v1/quotes/bulk/delete",
		"POST /api/v1/quotes/bulk/finalise",
		"POST /api/v1/quotes/bulk/mark-sent",
		"POST /api/v1/quotes/bulk/send",
	},

	// Rules the path does not tell right (#208: one kind of change on one
	// kind of record per rule).
	Named: map[string]iamDomain.Rule{
		// Uploading the emails' logo is a change to the email look, as
		// choosing its colour or taking the logo away (#387).
		"POST /api/v1/email-look/logo": "messages.email_look.update",
		// A WhatsApp confirmation link is a verification of the customer's
		// number, as a code sent to it (#344).
		"POST /api/v1/customers/:id/whatsapp-links": "contacts.customer_whatsapp_verifications.create",
		// A partner's fiscal corrections for their income-tax return: the
		// path would call them financial_year_income_tax_partner_corrections.
		"PUT /api/v1/financial-years/:id/income-tax/partners/:partner_id/corrections": "finance.income_tax_corrections.update",
		"PUT /api/v1/financial-years/:id/income-tax/partners/:partner_id/facts":       "finance.income_tax_partner_years.update",
		"PUT /api/v1/financial-years/:id/income-tax/params":                           "finance.income_tax_params.update",
		"PUT /api/v1/financial-years/:id/income-tax/kia":                              "finance.income_tax_kia.update",
		// Attaching a document to a purchase order, and starting a new
		// purchase order from a document: two different changes, which
		// the path would both call purchase_orders.documents.
		"POST /api/v1/procurement/purchase-orders/:id/documents": "buying.purchase_order_documents.create",
		"POST /api/v1/procurement/purchase-orders/documents":     "buying.purchase_orders.create_from_document",
		// Deleting many sent emails is the same change as deleting one
		// (#224), like the /bulk/ routes.
		"POST /api/v1/sent-emails/bulk-delete": "oms.sent_emails.delete",
		// A simple product with its default variant and SKU in one go
		// (#223): the same change as creating a product.
		"POST /api/v1/pms/products/simple": "pms.products.create",
		// Reopening an issued invoice (#281): its GET only says whether it
		// may, so the path reads as a collection; it is a change of the
		// invoice, like issuing or sending it.
		"POST /api/v1/invoices/:id/reopen": "oms.invoices.reopen",
		// Marking a refund paid back (#295) is part of refunding a line:
		// whoever may refund an item may record it paid.
		"POST /api/v1/sales-orders/:id/refunds/:refundId/mark-paid": "oms.line_item.refund",
		"POST /api/v1/sales-orders/:id/refunds/:refundId/check":     "oms.line_item.refund",
		"POST /api/v1/sales-orders/:id/refunds/:refundId/try-again": "oms.line_item.refund",
		"POST /api/v1/sales-orders/:id/refunds/:refundId/match":     "oms.line_item.refund",
		"POST /api/v1/sales-orders/:id/refunds/:refundId/undo-paid": "oms.line_item.refund",
		"POST /api/v1/sales-orders/:id/refunds/:refundId/dismiss":   "oms.line_item.refund",
		"POST /api/v1/sales-orders/:id/refunds/:refundId/send":      "oms.line_item.refund",
		// Making the credit note of a refund recorded after its invoice
		// was issued (#295) is part of recording that refund, as marking
		// it paid is: the same draft is made by itself for a refund from
		// packing. (oms.invoices.credit_note would allow a route it did
		// not before #208.)
		"POST /api/v1/sales-order-refunds/:refundId/credit-note": "oms.line_item.refund",
	},

	// Adding a record to a sub-collection the API does not list: the rule
	// is <parent>_<child>.create (#224), not <parents>.<child>.
	Collections: []string{
		"POST /api/v1/pms/products/:id/variants",
		"POST /api/v1/pms/variants/:id/skus",
		"POST /api/v1/pms/skus/:id/weight-packages",
		"POST /api/v1/procurement/purchase-orders/:id/line-items",
		"POST /api/v1/procurement/purchase-orders/:id/invoices",
		"POST /api/v1/bank-accounts/:id/transactions",
		"POST /api/v1/theme/themes/:themeId/sessions",
	},

	// Bulk routes whose path parameter is the change: the same rule as
	// that change on one record.
	ByParam: map[string]middleware.ParamRules{
		"POST /api/v1/incoming-documents/bulk/:action": {Param: "action", Rules: map[string]iamDomain.Rule{
			"delete": "finance.incoming_documents.delete",
			"book":   "finance.incoming_documents.book",
		}},
	},

	// Rules a use case checks itself, on top of the route's: offered on
	// the Users page like the route rules.
	UseCaseRules: []iamDomain.Rule{
		// A customer_user refunding a line while packing (the route is
		// staff work; application/oms RefundLineItemUseCase).
		"oms.line_item.refund",
	},

	// Rules that also allow the sub-steps of their action (#222, the
	// owner's option A): an owner grants "import statements" or "create
	// orders", and the admin's button for it calls these routes too
	// (frontend/src/auth/actionRules.json lists every button's routes;
	// TestEveryAdminActionIsCoveredByItsRules checks them). Each route
	// still accepts its own rule as well. A route that addresses a record
	// by its path is included only for the caller's own records
	// (OwnRecordOnly, #231); everything else an action makes goes with its
	// main call (a simple product with its SKU, a manual collection with
	// its products, a CSV import with its column mapping).
	Includes: map[iamDomain.Rule][]string{
		// A statement is read before it is imported.
		"finance.bank_imports.create": {
			"POST /api/v1/bank-imports/preview",
		},
		// A new order is typed as a draft that saves itself, and is
		// confirmed or discarded.
		"oms.sales_orders.create": {
			"POST /api/v1/sales-order-drafts",
			"PUT /api/v1/sales-order-drafts/:id",
			"DELETE /api/v1/sales-order-drafts/:id",
		},
	},

	// Included routes that address a record by its path: through the
	// including rule alone, only a record the caller made
	// (tenant.OwnRecordsOnly; the use case checks it, #231).
	OwnRecordOnly: []string{
		// application/oms OrderDraftsUseCase: one's own drafts only.
		"PUT /api/v1/sales-order-drafts/:id",
		"DELETE /api/v1/sales-order-drafts/:id",
	},

	// Writes only owners and admins (some: only the shop's owner) may
	// make, whatever rules a user holds: each
	// is behind a fixed role gate, or an admin check in its handler or use
	// case. No rule is offered for them on the Users page, and the role
	// guard turns a customer_user away there (#231 follow-up).
	// TestOwnerOnlyIsEveryFixedRoleGate keeps this equal to the gates and
	// checks (it reads the call graph). A path covers every write at or
	// under it.
	OwnerOnly: []string{
		// Settings, sender identities, payment methods (router.go).
		"/api/v1/settings",
		"/api/v1/sender-identities",
		"/api/v1/payment-methods",
		// The books: ledger, journal, VAT, assets, years, owners (handlers
		// bookkeeping, journal, vatreturn, owners; router.go ledger group).
		"/api/v1/legal-form",
		"/api/v1/partners",
		"/api/v1/chart",
		"/api/v1/ledger-accounts",
		"/api/v1/ledger-roles",
		"/api/v1/vat-codes",
		"/api/v1/books-start",
		"/api/v1/fiscal-year-start",
		"/api/v1/opening-balance",
		"/api/v1/stock-books",
		"/api/v1/posting-catch-up",
		"/api/v1/posting-problems",
		"/api/v1/journal-entries",
		"/api/v1/financial-years",
		"/api/v1/vat-returns",
		"/api/v1/vat-frequency",
		"/api/v1/oss",
		"/api/v1/fixed-assets",
		"/api/v1/fixed-asset-accounts",
		// Order payments and their backfills (router.go).
		"/api/v1/sales-order-backfills",
		"POST /api/v1/integrations/connections/:id/backfill-order-payments",
		// The route planner's connection (router.go).
		"POST /api/v1/integrations/openrouteservice/connect",
		"POST /api/v1/integrations/openrouteservice/connections/:id/test",
		// Purchase planning (router.go).
		"POST /api/v1/procurement/recommendations/purchase-orders",
		// Users and groups (handlers/iam), the order-total repair
		// (handlers/invoices): checked in the handler.
		"/api/v1/iam/groups",
		"POST /api/v1/invoices/order-total-repair",
		// Moving booked payments between money accounts (#325,
		// handlers/invoices): checked in the handler.
		"/api/v1/invoices/payment-moves",
		// The import from the old bookkeeping app, the assistant, the
		// newsletter list, the storefront's themes.
		"/api/v1/moneybird-import",
		"/api/v1/assistant",
		"/api/v1/newsletter",
		"/api/v1/theme",

		// Checked in the use case (tenant.IsTenantAdmin) -- the shop's
		// set-up and money out:
		// bank connections and their settings (application/banking),
		"/api/v1/bank-connection-settings",
		"/api/v1/bank-connections",
		// custom fields (application/customfields),
		"/api/v1/custom-fields",
		// couriers, their payouts and delivery settings
		// (application/deliveries),
		"/api/v1/deliveries/couriers",
		"/api/v1/deliveries/payouts",
		"PUT /api/v1/deliveries/settings",
		// exchange-rate settings and the ECB fetch (application/fx),
		"PUT /api/v1/fx/settings",
		"POST /api/v1/fx/ecb-fetch",
		// the incoming mailbox (application/emailin),
		"/api/v1/incoming-mailbox",
		// company lookup settings and key (application/lookups),
		"/api/v1/lookup-settings",
		// merging two products, which can't be undone (application/pms),
		"POST /api/v1/pms/products/:id/merge",
		// the setup checklist (application/setup),
		"/api/v1/setup-checklist",
		// carriers, method mappings, shipping providers, the shop's
		// addresses and default shipping connection (application/shipping).
		"/api/v1/shipping/carriers",
		"/api/v1/shipping/method-mappings",
		"/api/v1/shipping/providers",
		"PUT /api/v1/shipping/addresses",
		"PATCH /api/v1/shipping/preferences",
		// Signing out all phones of a user whose role changed or who was
		// blocked or removed (application/iam RevokeUserDevices).
		"DELETE /api/v1/iam/users/:user_id/devices",
	},

	// Writes only the platform's super admin may make, not even the shop's
	// owner: owner-only to the guard as well. Each is behind
	// RequireRole(RoleSuperAdmin), or a tenant.IsSuperAdmin check in its
	// handler or use case; TestOwnerOnlyIsEveryFixedRoleGate keeps this
	// equal to them (#244).
	SuperAdminOnly: []string{
		// The scheduler (router.go) and dead letters (handlers/deadletters,
		// application/deadletters).
		"/api/v1/scheduler",
		"/api/v1/admin",
	},

	// Routes that also remove a record the request names in its body:
	// without one of these rules (the record's own), only a record the
	// caller made (tenant.OwnRecordsOnly; the use case checks it).
	OwnRecordUnless: map[string][]iamDomain.Rule{
		// Confirming a draft (draft_id) removes it, like discarding it:
		// "create orders" alone confirms one's own drafts; the drafts'
		// delete rule, owners and admins any draft (application/oms
		// CreateSalesOrderUseCase).
		"POST /api/v1/sales-orders": {"oms.sales_order_drafts.delete"},
	},

	// Sent as POST because the list of ids is long, but they only read.
	Read: []string{
		"POST /api/v1/invoices/bulk/pdf",
		"POST /api/v1/quotes/bulk/pdf",
		"POST /api/v1/sales-orders/bulk/pdf",
		// What invoicing past orders would do (#326): it writes nothing.
		"POST /api/v1/invoices/from-orders/preview",
		// A link to a document's file (#270): opening it reads that file
		// through its own route, as the user who made the link.
		"POST /api/v1/file-links",
		// The supplier issues email for the chosen issues (#409): it only
		// renders the shop's template.
		"POST /api/v1/procurement/purchase-orders/:id/supplier-issues/email-text",
	},
}

// publicWrites are the write routes outside the JWT, so outside the role
// guard: each authenticates its own caller (or is meant for anyone).
// The tests check it, and the guard's rule catalogue leaves these routes
// out (no rule applies to them); adding a route here is a security
// decision, give the reason.
var publicWrites = []string{
	// Provider webhooks: verified by the connection's own secret.
	"POST /api/v1/webhooks/v1/:tenant_id/:provider",
	"POST /api/v1/webhooks/v1/:tenant_id/:provider/:token",
	// WooCommerce posts the keys back after the owner approved the
	// connection; the signed state token from the owner's own connect call
	// is the credential.
	"POST /api/v1/integrations/woocommerce/connect/callback",
	// A scanner claims its pairing with the one-time code an already
	// signed-in user created; no token exists yet.
	"POST /api/v1/iam/scanner-pairing/claim",
	// The phone app trades the one-time code of /mobile-login (with its
	// PKCE verifier) for a device token, and the device token for a
	// session; both are the credential (rate limited per IP).
	"POST /api/v1/iam/devices/token",
	"POST /api/v1/iam/devices/session",
	// The POS desktop app, authenticated by its lm2 licence.
	"POST /api/v1/pos/sales-orders",
	// A customer answering a quote online: the link's token is the
	// credential (rate limited per IP).
	"POST /api/v1/public/quotes/:token/accept",
	"POST /api/v1/public/quotes/:token/reject",
	// A customer confirming a new email address (#344): the link's token
	// is the credential (rate limited per IP).
	"POST /api/v1/public/email-changes/:token/confirm",
	// A shop's own server, for its signed-in customer (#344): a server API
	// key is the credential (limited per shop).
	"POST /api/v1/channel/v1/contacts/lookup",
	"POST /api/v1/channel/v1/contacts/tracking",
	"POST /api/v1/channel/v1/contacts/email-changes",
	"POST /api/v1/channel/v1/contacts/whatsapp-links",
	"POST /api/v1/channel/v1/contacts/whatsapp-stop",
	// The storefront API, called by the shopper's browser with the
	// channel's storefront key (and the cart / account / wishlist token).
	"POST /api/v1/storefront/v1/carts",
	"PUT /api/v1/storefront/v1/carts/:token/items",
	"PUT /api/v1/storefront/v1/carts/:token/coupon",
	"POST /api/v1/storefront/v1/carts/:token/shipping-options",
	"POST /api/v1/storefront/v1/carts/:token/payment-intent",
	"POST /api/v1/storefront/v1/carts/:token/checkout",
	"POST /api/v1/storefront/v1/newsletter/subscriptions",
	"POST /api/v1/storefront/v1/newsletter/confirmations",
	"POST /api/v1/storefront/v1/newsletter/unsubscriptions",
	"POST /api/v1/storefront/v1/auth/magic-link",
	"POST /api/v1/storefront/v1/auth/session",
	"DELETE /api/v1/storefront/v1/account/:token",
	"POST /api/v1/storefront/v1/recommendations/cart",
	"POST /api/v1/storefront/v1/wishlists",
	"PUT /api/v1/storefront/v1/wishlists/:token/items",
	"POST /api/v1/storefront/v1/products/:id/reviews",
	// The storefront-hosted theme editor, authenticated by the edit
	// session an owner or admin opened (POST /theme/themes/:themeId/
	// sessions, which the role guard covers).
	"POST /api/v1/theme-editor/draft",
	"PUT /api/v1/theme-editor/draft/settings",
	"PUT /api/v1/theme-editor/draft/documents/:kind/:key",
	"POST /api/v1/theme-editor/draft/pages",
	"DELETE /api/v1/theme-editor/draft/pages/:key",
	"POST /api/v1/theme-editor/publish",
	"POST /api/v1/theme-editor/preview-sessions",
	"POST /api/v1/theme-editor/assets",
	"PATCH /api/v1/theme-editor/assets/:assetId",
	"DELETE /api/v1/theme-editor/assets/:assetId",
}
