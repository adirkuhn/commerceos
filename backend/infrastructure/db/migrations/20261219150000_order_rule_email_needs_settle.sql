-- +goose Up

-- A rule that emails the invoice also records the checkout payment
-- (#205, domain/workflows ErrRuleEmailNeedsSettle): without it a paid
-- order's emailed invoice asks the customer to pay again. Settle acts only
-- on paid orders -- an unpaid one is issued asking to be paid as before --
-- and a paid order whose payment can't be recorded stops before the email
-- and tells the shop why. So turning it on for such rules loses nothing.
--
-- Data only, add-only: the previous image reads these rows as any rule
-- with Settle on. Each rule changed raises its settings.order_invoice_rule.
-- updated event (docs/events.md), as an edit in the admin would, by the
-- system, with reason email_needs_settle; the outbox has no RLS.
SELECT set_config('app.current_tenant', 'bypass_rls', true);
WITH changed AS (
    UPDATE order_invoice_rules SET settle = TRUE, updated_at = now()
    WHERE send_email AND NOT settle
    RETURNING id, tenant_id
), ev AS (
    SELECT gen_random_uuid() AS event_id, now() AS occurred_at, id, tenant_id FROM changed
)
INSERT INTO outbox_messages (event_id, subject, payload, occurred_at)
SELECT event_id, 'settings.order_invoice_rule.updated',
    jsonb_build_object(
        'event', 'settings.order_invoice_rule.updated',
        'event_id', event_id,
        'occurred_at', occurred_at,
        'tenant_id', tenant_id,
        'actor', jsonb_build_object('type', 'system'),
        'entity_id', id,
        'changes', jsonb_build_object('settle', jsonb_build_object('before', FALSE, 'after', TRUE)),
        'data', jsonb_build_object('reason', 'email_needs_settle')),
    occurred_at
FROM ev;

-- +goose Down
-- Nothing to undo: a rule with Settle on is valid in every image, and
-- turning it off again would bring back the "please pay" email.
SELECT 1;
