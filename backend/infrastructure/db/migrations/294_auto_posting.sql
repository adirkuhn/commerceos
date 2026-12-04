-- +goose Up

-- Documents post themselves to the journal (application/posting): issued
-- sales invoices and credit notes, booked incoming documents, payments
-- typed in by hand, and bank transactions with what they are matched
-- with. A line may name the VAT code it falls under -- on the turnover or
-- cost it is charged on (whose amount is the VAT base) and on the VAT
-- itself -- and the customer or supplier it is owed by or to.
--
-- The party is a plain id, not a foreign key: a customer or supplier may
-- be deleted later, and a posted line can neither block that nor change.
ALTER TABLE vat_codes ADD CONSTRAINT vat_codes_tenant_id_key UNIQUE (tenant_id, id);

ALTER TABLE journal_lines
    ADD COLUMN vat_code_id UUID,
    ADD COLUMN customer_id UUID,
    ADD COLUMN supplier_id UUID,
    ADD CONSTRAINT journal_lines_one_party_chk CHECK (customer_id IS NULL OR supplier_id IS NULL),
    ADD CONSTRAINT journal_lines_vat_code_fk FOREIGN KEY (tenant_id, vat_code_id)
        REFERENCES vat_codes (tenant_id, id) ON DELETE RESTRICT;

CREATE INDEX journal_lines_vat_code_idx ON journal_lines (tenant_id, vat_code_id) WHERE vat_code_id IS NOT NULL;
CREATE INDEX journal_entries_source_lookup_idx ON journal_entries (tenant_id, source_type, source_id)
    WHERE source_type IS NOT NULL;

-- A document that could not be posted, and why (code), until a later try
-- posts it. One row per document; attempts counts the tries.
CREATE TABLE posting_problems (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     UUID        NOT NULL,
    source_type   TEXT        NOT NULL CHECK (source_type IN ('sales_invoice', 'incoming_document', 'invoice_payment',
                      'incoming_payment', 'bank_transaction')),
    source_id     UUID        NOT NULL,
    code          TEXT        NOT NULL CHECK (code ~ '^[A-Z][A-Z_]*$'),
    attempts      INTEGER     NOT NULL DEFAULT 1 CHECK (attempts >= 1),
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, source_type, source_id)
);

ALTER TABLE posting_problems ENABLE ROW LEVEL SECURITY;
ALTER TABLE posting_problems FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON posting_problems
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Daily: every shop with a chart of accounts has what was missed posted
-- (documents never posted, and postings of documents that are gone).
INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES ('journal_posting', TRUE, 1440)
    ON CONFLICT (job_key) DO NOTHING;

-- +goose Down
DELETE FROM scheduled_jobs WHERE job_key = 'journal_posting';
DROP TABLE posting_problems;
DROP INDEX journal_entries_source_lookup_idx;
ALTER TABLE journal_lines
    DROP CONSTRAINT journal_lines_vat_code_fk,
    DROP CONSTRAINT journal_lines_one_party_chk,
    DROP COLUMN supplier_id,
    DROP COLUMN customer_id,
    DROP COLUMN vat_code_id;
ALTER TABLE vat_codes DROP CONSTRAINT vat_codes_tenant_id_key;
