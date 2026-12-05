-- +goose Up
-- A shop's one-off imports of a Moneybird administration. The API token is
-- kept encrypted only while an import may run, and cleared when it
-- finishes, fails for good or is cancelled.
CREATE TABLE moneybird_imports (
    id                  UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id           UUID        NOT NULL,
    administration_id   TEXT        NOT NULL,
    administration_name TEXT        NOT NULL DEFAULT '',
    state               TEXT        NOT NULL CHECK (state IN ('queued', 'running', 'done', 'failed', 'cancelled')),
    -- step is the index of the step under way in the importer's step list.
    step                INTEGER     NOT NULL DEFAULT 0 CHECK (step >= 0),
    failures            INTEGER     NOT NULL DEFAULT 0 CHECK (failures >= 0),
    next_run_at         TIMESTAMPTZ NOT NULL,
    last_error          TEXT        NOT NULL DEFAULT '',
    token_encrypted     TEXT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at         TIMESTAMPTZ,
    UNIQUE (tenant_id, id),
    -- Only an import that may still run keeps its token.
    CHECK (token_encrypted IS NULL OR state IN ('queued', 'running'))
);
-- One import under way per shop.
CREATE UNIQUE INDEX moneybird_imports_one_active ON moneybird_imports (tenant_id) WHERE state IN ('queued', 'running');
CREATE INDEX moneybird_imports_due ON moneybird_imports (next_run_at) WHERE state = 'queued';

-- What each step found, took in and refused.
CREATE TABLE moneybird_import_steps (
    tenant_id  UUID    NOT NULL,
    import_id  UUID    NOT NULL,
    kind       TEXT    NOT NULL,
    total      INTEGER NOT NULL DEFAULT 0 CHECK (total >= 0),
    done       INTEGER NOT NULL DEFAULT 0 CHECK (done >= 0),
    failed     INTEGER NOT NULL DEFAULT 0 CHECK (failed >= 0),
    position   INTEGER NOT NULL,
    PRIMARY KEY (import_id, kind),
    FOREIGN KEY (tenant_id, import_id) REFERENCES moneybird_imports (tenant_id, id) ON DELETE CASCADE
);

-- What a Moneybird record became here, per administration, so an import
-- run again skips it.
CREATE TABLE moneybird_import_links (
    tenant_id         UUID        NOT NULL,
    administration_id TEXT        NOT NULL,
    kind              TEXT        NOT NULL,
    source_id         TEXT        NOT NULL,
    target_id         TEXT        NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, administration_id, kind, source_id)
);

-- Records an import could not take in, or took in with a note.
CREATE TABLE moneybird_import_problems (
    tenant_id  UUID        NOT NULL,
    import_id  UUID        NOT NULL,
    step       TEXT        NOT NULL,
    source_id  TEXT        NOT NULL DEFAULT '',
    message    TEXT        NOT NULL,
    at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (import_id, step, source_id),
    FOREIGN KEY (tenant_id, import_id) REFERENCES moneybird_imports (tenant_id, id) ON DELETE CASCADE
);

ALTER TABLE moneybird_imports ENABLE ROW LEVEL SECURITY;
ALTER TABLE moneybird_imports FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON moneybird_imports
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);
ALTER TABLE moneybird_import_steps ENABLE ROW LEVEL SECURITY;
ALTER TABLE moneybird_import_steps FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON moneybird_import_steps
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);
ALTER TABLE moneybird_import_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE moneybird_import_links FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON moneybird_import_links
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);
ALTER TABLE moneybird_import_problems ENABLE ROW LEVEL SECURITY;
ALTER TABLE moneybird_import_problems FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON moneybird_import_problems
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES ('moneybird_import', TRUE, 1)
    ON CONFLICT (job_key) DO NOTHING;

-- +goose Down
DELETE FROM scheduled_jobs WHERE job_key = 'moneybird_import';
DROP TABLE moneybird_import_problems;
DROP TABLE moneybird_import_links;
DROP TABLE moneybird_import_steps;
DROP TABLE moneybird_imports;
