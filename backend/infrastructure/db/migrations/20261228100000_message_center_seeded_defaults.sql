-- +goose Up
-- Which built-in Message Center defaults (domain/messagecenter
-- DefaultTemplate.Key) each tenant was given or passed over, so a default
-- added later (#297: the packing changes messages) reaches shops seeded
-- before it existed exactly once, and a default a shop deleted never comes
-- back (application/messagecenter.EnsureMessageCenterDefaultsUseCase).
--
-- Every shop seeded so far had every default of its time: those keys are
-- recorded for it, so only the new ones are given. A new table: the
-- previous release does not read or write it.
CREATE TABLE message_center_seeded_defaults (
    tenant_id   UUID        NOT NULL,
    default_key TEXT        NOT NULL CHECK (char_length(default_key) BETWEEN 1 AND 100),
    seeded_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, default_key)
);

ALTER TABLE message_center_seeded_defaults ENABLE ROW LEVEL SECURITY;
ALTER TABLE message_center_seeded_defaults FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation ON message_center_seeded_defaults
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

INSERT INTO message_center_seeded_defaults (tenant_id, default_key, seeded_at)
SELECT s.tenant_id, k.default_key, s.seeded_at
FROM message_center_setups s
CROSS JOIN (VALUES ('order_confirmation'), ('order_status'), ('order_shipped'),
                   ('refund_issued'), ('refund_review'), ('stock_close_to_expiry')) AS k(default_key);

-- +goose Down
DROP TABLE IF EXISTS message_center_seeded_defaults;
