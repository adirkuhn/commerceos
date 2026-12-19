-- +goose Up
-- #208: a permission rule now grants one kind of change on one kind of
-- record (middleware.RouteAccess.Rules). Before, a rule was named after
-- the route's first path segment, so a sub-record's change shared its
-- parent's rule (deleting a customer's shipping address needed, and so
-- allowed, contacts.customers.delete).
--
-- Grants keep what the owner meant, and none gives more than before
-- (cmd/api/route_rules_test.go checks both against the frozen snapshot
-- testdata/route_rules_before_208.golden):
--
-- * A rule whose name still exists keeps it, and now allows only the
--   change its name says (contacts.customers.delete: deleting the
--   customer, no longer its addresses or contact persons). Its
--   sub-records' new rules are NOT copied to it: those changes were
--   allowed only because the old names were too coarse, and copying them
--   would hand out rights nobody chose on the Users page.
-- * A rule whose name no route checks any more (e.g.
--   contacts.customers.shipping_addresses for adding an address) is
--   copied below to the rules of exactly the routes it allowed. The old
--   row stays (add-only: the previous version still reads it); it grants
--   nothing now and the Users page marks it so.
--
-- Each copied grant raises iam.group_permission.assigned, like a grant
-- made on the Users page, with actor system and data.replaces = the old
-- rule.
SELECT set_config('app.current_tenant', 'bypass_rls', true);

WITH renames (old_rule, new_rule) AS (VALUES
    ('assistant.assistant.cancel', 'assistant.requests.cancel'),
    ('assistant.assistant.confirm', 'assistant.request_proposals.confirm'),
    ('assistant.assistant.reject', 'assistant.request_proposals.reject'),
    ('assistant.assistant.reply', 'assistant.requests.reply'),
    ('assistant.assistant.requests', 'assistant.requests.create'),
    ('assistant.assistant.retry', 'assistant.requests.retry'),
    ('buying.purchase_orders.documents', 'buying.purchase_order_documents.create'),
    ('buying.purchase_orders.documents', 'buying.purchase_orders.create_from_document'),
    ('buying.purchase_orders.email', 'buying.purchase_order_supplier_issues.email'),
    ('contacts.customers.contact_persons', 'contacts.customer_contact_persons.create'),
    ('contacts.customers.shipping_addresses', 'contacts.customer_shipping_addresses.create'),
    ('deliveries.payouts.delete', 'deliveries.payout_files.delete'),
    ('deliveries.payouts.files', 'deliveries.payout_files.create'),
    ('finance.bank_accounts.payouts', 'finance.bank_account_payouts.create'),
    ('finance.bank_connection_settings.delete', 'finance.bank_connection_settings_key.delete'),
    ('finance.bank_connections.accounts', 'finance.bank_connection_accounts.create'),
    ('finance.bank_connections.complete', 'finance.bank_connections_consents.complete'),
    ('finance.bank_connections.update', 'finance.bank_connection_key.update'),
    ('finance.bank_connections.update', 'finance.bank_connection_signing_key.update'),
    ('finance.bank_transactions.batch', 'finance.bank_transaction_matches.batch'),
    ('finance.bank_transactions.matches', 'finance.bank_transaction_matches.create'),
    ('finance.incoming_documents.attachments', 'finance.incoming_document_attachments.create'),
    ('finance.incoming_documents.lines', 'finance.incoming_document_read.lines'),
    ('finance.incoming_documents.payments', 'finance.incoming_document_payments.create'),
    ('finance.moneybird_import.decision', 'finance.moneybird_import_reviews.decision'),
    ('finance.moneybird_import.delete', 'finance.moneybird_import_token.delete'),
    ('finance.moneybird_import.update', 'finance.moneybird_import_token.update'),
    ('finance.oss.file', 'finance.oss_returns.file'),
    ('finance.oss.update', 'finance.oss_rates.update'),
    ('finance.oss.update', 'finance.oss_registration.update'),
    ('finance.vat_codes.update', 'finance.vat_code_revenue_account.update'),
    ('iam.groups.members', 'iam.group_members.create'),
    ('iam.groups.permissions', 'iam.group_permissions.create'),
    ('integrations.connections.category_links', 'integrations.connection_category_links.create'),
    ('integrations.connections.link', 'integrations.connection_bol_offers.link'),
    ('integrations.connections.move', 'integrations.connection_bol_listings.move'),
    ('integrations.connections.new_offer', 'integrations.connection_bol_listings.new_offer'),
    ('integrations.connections.preview', 'integrations.connection_bol_pricing.preview'),
    ('integrations.connections.provider_webhooks', 'integrations.connection_provider_webhooks.create'),
    ('integrations.connections.update', 'integrations.connection_bol_override_variants.update'),
    ('integrations.connections.update', 'integrations.connection_bol_overrides.update'),
    ('integrations.connections.update', 'integrations.connection_bol_product_content.update'),
    ('integrations.connections.update', 'integrations.connection_settings.update'),
    ('integrations.connections.update', 'integrations.connection_sync_schedules.update'),
    ('integrations.openrouteservice.test', 'integrations.openrouteservice_connections.test'),
    ('integrations.woocommerce.manual', 'integrations.woocommerce_connect.manual'),
    ('integrations.woocommerce.start', 'integrations.woocommerce_connect.start'),
    ('messages.conversations.delete', 'messages.conversation_messages.delete'),
    ('oms.invoice_workflows.order_rules', 'oms.invoice_workflow_order_rules.create'),
    ('oms.invoices.order_payment', 'oms.invoice_order_payment.create'),
    ('oms.invoices.payments', 'oms.invoice_payments.create'),
    ('oms.invoices.reminders', 'oms.invoice_reminders.create'),
    ('oms.sales_orders.line_items', 'oms.sales_order_line_items.create'),
    ('oms.sales_orders.link_sku', 'oms.sales_order_line_items.link_sku'),
    ('pms.products.media', 'pms.product_media.create'),
    ('pms.skus.barcode_aliases', 'pms.sku_barcode_aliases.create'),
    ('pms.skus.correction', 'pms.sku_cost_price.correction'),
    ('pms.skus.link_existing', 'pms.sku_weight_packages.link_existing'),
    ('pms.skus.scale_code_aliases', 'pms.sku_scale_code_aliases.create'),
    ('settings.lookup_settings.delete', 'settings.lookup_settings_kvk_key.delete'),
    ('settings.lookup_settings.test', 'settings.lookup_settings_kvk_key.test'),
    ('settings.setup_checklist.delete', 'settings.setup_checklist_dismissal.delete'),
    ('settings.setup_checklist.update', 'settings.setup_checklist_dismissal.update'),
    ('shipping.connections.export_order', 'shipping.connection_sales_orders.export_order'),
    ('shipping.connections.update', 'shipping.connection_carrier_overrides.update'),
    ('shipping.connections.update', 'shipping.connection_settings.update'),
    ('shipping.postnl.update', 'shipping.postnl_connections.update'),
    ('shipping.shipments.refresh', 'shipping.shipment_tracking_events.refresh'),
    ('wms.batches.expiry_acknowledgements', 'wms.batch_expiry_acknowledgements.create'),
    ('wms.skus.batches', 'wms.sku_batches.create'),
    ('wms.skus.movements', 'wms.sku_movements.create')
), copied AS (
    INSERT INTO iam_group_permissions (group_id, tenant_id, rule, created_at)
    SELECT DISTINCT gp.group_id, gp.tenant_id, r.new_rule, NOW()
    FROM iam_group_permissions gp
    JOIN renames r ON r.old_rule = gp.rule
    ON CONFLICT (group_id, rule) DO NOTHING
    RETURNING group_id, tenant_id, rule
), events AS (
    SELECT gen_random_uuid() AS event_id, NOW() AS occurred_at, c.group_id, c.tenant_id, c.rule, r.old_rule
    FROM copied c
    JOIN renames r ON r.new_rule = c.rule
)
INSERT INTO outbox_messages (event_id, subject, payload, occurred_at)
SELECT e.event_id, 'iam.group_permission.assigned',
       jsonb_build_object(
           'event', 'iam.group_permission.assigned',
           'event_id', e.event_id,
           'occurred_at', e.occurred_at,
           'tenant_id', e.tenant_id,
           'actor', jsonb_build_object('type', 'system'),
           'entity_id', e.group_id,
           'data', jsonb_build_object('rule', e.rule, 'replaces', e.old_rule)),
       e.occurred_at
FROM events e;

-- +goose Down
-- Nothing to undo: the copied grants name rules the previous version
-- never checks, so they grant nothing there.
SELECT 1;
