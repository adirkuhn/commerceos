-- +goose Up
-- #224: every permission rule reads as a change. Adding a record to a
-- sub-collection is now <parent>_<child>.create (pms.products.variants ->
-- pms.product_variants.create; middleware.RouteAccess.Collections), and
-- deleting many sent emails needs the same rule as deleting one
-- (oms.sent_emails.bulk_delete -> oms.sent_emails.delete), like every
-- /bulk/ route.
--
-- As with #208 (20261219160000_fine_permission_rules.sql), a grant of a
-- renamed rule is copied to its new name, the old row stays (add-only:
-- the previous version still reads it; it grants nothing now and the
-- Users page marks it so), and no copy gives more than before
-- (cmd/api/route_rules_test.go). oms.sent_emails.bulk_delete already let
-- its holder delete any one sent email (a bulk of one), so copying it to
-- oms.sent_emails.delete widens nothing.
--
-- Each copied grant raises iam.group_permission.assigned, like a grant
-- made on the Users page, with actor system and data.replaces = the old
-- rule.
SELECT set_config('app.current_tenant', 'bypass_rls', true);

WITH renames (old_rule, new_rule) AS (VALUES
    ('buying.purchase_orders.invoices', 'buying.purchase_order_invoices.create'),
    ('buying.purchase_orders.line_items', 'buying.purchase_order_line_items.create'),
    ('finance.bank_accounts.transactions', 'finance.bank_account_transactions.create'),
    ('oms.sent_emails.bulk_delete', 'oms.sent_emails.delete'),
    ('pms.products.variants', 'pms.product_variants.create'),
    ('pms.skus.weight_packages', 'pms.sku_weight_packages.create'),
    ('pms.variants.skus', 'pms.variant_skus.create'),
    ('storefront.themes.sessions', 'storefront.theme_sessions.create')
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
-- Nothing to undo. Seven of the copied grants name rules the previous
-- version never checks, so they grant nothing there. The eighth,
-- oms.sent_emails.delete, it does check (deleting one sent email): a
-- group that held only oms.sent_emails.bulk_delete may now delete one
-- there too, which bulk_delete already allowed (a bulk of one), so the
-- grants stay.
SELECT 1;
