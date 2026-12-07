-- +goose Up
-- Whether a Moneybird contact was taken in as a customer or supplier
-- already here (merged) rather than added new: the import's summary
-- counts it.
ALTER TABLE moneybird_import_links ADD COLUMN merged BOOLEAN NOT NULL DEFAULT FALSE;

-- Contacts held because only their company name matched a customer or
-- supplier here: neither merged nor added until the owner decides. The
-- contact's details are kept only while it waits, so the decision can be
-- carried out without reading Moneybird again.
CREATE TABLE moneybird_import_reviews (
    tenant_id         UUID        NOT NULL,
    administration_id TEXT        NOT NULL,
    kind              TEXT        NOT NULL CHECK (kind IN ('customer', 'supplier')),
    source_id         TEXT        NOT NULL,
    -- The customer or supplier it was held against.
    candidate_id      UUID        NOT NULL,
    contact           JSONB       NOT NULL DEFAULT '{}'::jsonb,
    decision          TEXT        CHECK (decision IN ('merge', 'create')),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_at        TIMESTAMPTZ,
    PRIMARY KEY (tenant_id, administration_id, kind, source_id),
    CHECK ((decision IS NULL) = (decided_at IS NULL))
);
CREATE INDEX moneybird_import_reviews_pending ON moneybird_import_reviews (tenant_id, administration_id, created_at)
    WHERE decision IS NULL;

ALTER TABLE moneybird_import_reviews ENABLE ROW LEVEL SECURITY;
ALTER TABLE moneybird_import_reviews FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON moneybird_import_reviews
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE moneybird_import_reviews;
ALTER TABLE moneybird_import_links DROP COLUMN merged;
