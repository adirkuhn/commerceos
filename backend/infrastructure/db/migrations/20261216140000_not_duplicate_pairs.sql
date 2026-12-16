-- +goose Up

-- Pairs of records the shop said are two different records ("Not a
-- duplicate": keep both), so the list of suspected duplicates of that kind
-- of record leaves them out. One table for every kind (entity, as in
-- domain/dedupe); a pair is stored once, the smaller id first. A row of a
-- record that is later deleted matches nothing any more.
CREATE TABLE not_duplicate_pairs (
    tenant_id  UUID        NOT NULL,
    entity     TEXT        NOT NULL CHECK (entity IN ('incoming_document')),
    first_id   UUID        NOT NULL,
    second_id  UUID        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, entity, first_id, second_id),
    CHECK (first_id < second_id)
);

ALTER TABLE not_duplicate_pairs ENABLE ROW LEVEL SECURITY;
ALTER TABLE not_duplicate_pairs FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON not_duplicate_pairs
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- +goose Down
DROP TABLE not_duplicate_pairs;
