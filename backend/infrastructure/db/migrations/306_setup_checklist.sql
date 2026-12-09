-- +goose Up

-- The first-run set-up checklist (domain/setup) reads every step from the
-- shop's own state; the only thing kept is that an owner or admin hid it.
-- No row: the checklist shows. commerceos_app gets its grants from 020's
-- ALTER DEFAULT PRIVILEGES.
CREATE TABLE setup_checklist_dismissals (
    tenant_id    UUID        PRIMARY KEY,
    dismissed_at TIMESTAMPTZ NOT NULL,
    dismissed_by UUID
);

ALTER TABLE setup_checklist_dismissals ENABLE ROW LEVEL SECURITY;
ALTER TABLE setup_checklist_dismissals FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON setup_checklist_dismissals
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE IF EXISTS setup_checklist_dismissals;
