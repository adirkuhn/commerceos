-- +goose Up

-- Which provider a live connection's reading came through. Two providers
-- reading one account (a switch from Revolut's API to Enable Banking, or
-- back) are two feeds of the same transactions: the second one's rows
-- adopt the first one's instead of being added again, as a CAMT statement
-- does with a CSV export's rows (domain/banking SameFeed). NULL on a
-- statement file, and on a reading stored before this column, whose
-- provider is not known.
ALTER TABLE bank_imports ADD COLUMN provider TEXT
    CHECK (provider IS NULL OR (format = 'api' AND provider IN ('enablebanking', 'revolut')));

-- Readings since the account's current connection was made came through
-- it (an account is read through one connection at a time). Older ones
-- stay unknown: they came through a connection since removed.
SELECT set_config('app.current_tenant', 'bypass_rls', true);
UPDATE bank_imports i SET provider = c.provider
FROM bank_connection_accounts ca
JOIN bank_connections c ON c.tenant_id = ca.tenant_id AND c.id = ca.connection_id
WHERE i.format = 'api' AND i.provider IS NULL
  AND ca.tenant_id = i.tenant_id AND ca.account_id = i.account_id
  AND i.created_at >= c.created_at;

-- +goose Down
ALTER TABLE bank_imports DROP COLUMN provider;
