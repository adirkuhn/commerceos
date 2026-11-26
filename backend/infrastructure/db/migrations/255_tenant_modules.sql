-- +goose Up
-- The modules a shop turned on or off (domain/settings.ModuleSet). Only
-- choices are stored: a module without a row takes its default, and the
-- module list itself lives in the domain, so a new module needs no
-- migration. commerceos_app gets its grants from 020's ALTER DEFAULT
-- PRIVILEGES.
CREATE TABLE tenant_modules (
    tenant_id  UUID        NOT NULL,
    module     TEXT        NOT NULL,
    enabled    BOOLEAN     NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, module)
);

ALTER TABLE tenant_modules ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_modules FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation ON tenant_modules
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- The AI assistant is off by default; shops that already set up an AI
-- connection keep it.
INSERT INTO tenant_modules (tenant_id, module, enabled, updated_at)
SELECT tenant_id, 'assistant', TRUE, NOW() FROM ai_connections
ON CONFLICT DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS tenant_modules;
