-- +goose Up

-- Documents in another currency than the shop's are booked in the shop's
-- currency at the exchange rate they keep (domain/fx.Freeze): typed in on
-- the draft, or the rate of the issue (or document) date, fixed when the
-- invoice is issued or the document booked. NULL in the shop's own
-- currency, and on a draft that follows the rate of its date. Same scale
-- as exchange_rates_daily: 1 unit of the shop's currency in millionths of
-- the document's.
ALTER TABLE invoices ADD COLUMN fx_rate_micros BIGINT
    CHECK (fx_rate_micros > 0 AND fx_rate_micros <= 10000000000000);
ALTER TABLE incoming_documents ADD COLUMN fx_rate_micros BIGINT
    CHECK (fx_rate_micros > 0 AND fx_rate_micros <= 10000000000000);

-- A journal line of a document or bank account in another currency keeps
-- that amount next to amount_minor (always the shop's currency): it is
-- not derivable once each line is rounded on its own.
ALTER TABLE journal_lines
    ADD COLUMN foreign_currency     CHAR(3) CHECK (foreign_currency ~ '^[A-Z]{3}$'),
    ADD COLUMN foreign_amount_minor BIGINT,
    ADD CONSTRAINT journal_lines_foreign_pair CHECK ((foreign_currency IS NULL) = (foreign_amount_minor IS NULL));

-- The exchange result role (gains and losses when a document in another
-- currency is paid at another rate) for charts set up before it: an RGS
-- chart's own exchange differences account when it has one, else a new
-- account on the first free number.
SELECT set_config('app.current_tenant', 'bypass_rls', true);

UPDATE ledger_accounts SET role = 'exchange_result'
WHERE id IN (
    SELECT DISTINCT ON (a.tenant_id) a.id
    FROM ledger_accounts a
    WHERE a.taxonomy = 'WFbeWisWis' AND a.role = ''
      AND NOT EXISTS (SELECT 1 FROM ledger_accounts h WHERE h.tenant_id = a.tenant_id AND h.role = 'exchange_result')
    ORDER BY a.tenant_id, a.code);

INSERT INTO ledger_accounts (tenant_id, code, name, type, taxonomy, role, position)
SELECT s.tenant_id,
       (SELECT MIN(n) FROM generate_series(base.code, base.code + 100000) n
         WHERE NOT EXISTS (SELECT 1 FROM ledger_accounts x WHERE x.tenant_id = s.tenant_id AND x.code = n::text))::text,
       CASE WHEN s.scheme = 'nl-rgs-3.8' THEN 'Valutakoersverschillen'
            WHEN ts.language = 'nl' THEN 'Koersverschillen'
            WHEN ts.language = 'pt-BR' THEN 'Variação cambial'
            ELSE 'Exchange differences' END,
       'financial',
       CASE WHEN s.scheme = 'nl-rgs-3.8' THEN 'WFbeWisWis' ELSE '' END,
       'exchange_result',
       COALESCE((SELECT MAX(position) + 1 FROM ledger_accounts p WHERE p.tenant_id = s.tenant_id), 0)
FROM chart_setups s
CROSS JOIN LATERAL (SELECT CASE WHEN s.scheme = 'nl-rgs-3.8' THEN 8407010 ELSE 4950 END AS code) base
LEFT JOIN tenant_settings ts ON ts.tenant_id = s.tenant_id
WHERE EXISTS (SELECT 1 FROM ledger_accounts c WHERE c.tenant_id = s.tenant_id)
  AND NOT EXISTS (SELECT 1 FROM ledger_accounts h WHERE h.tenant_id = s.tenant_id AND h.role = 'exchange_result');

-- +goose Down
SELECT set_config('app.current_tenant', 'bypass_rls', true);
-- The accounts stay (an RGS chart may have had its own before); the role
-- comes off.
UPDATE ledger_accounts SET role = '' WHERE role = 'exchange_result';
ALTER TABLE journal_lines DROP CONSTRAINT journal_lines_foreign_pair,
    DROP COLUMN foreign_amount_minor, DROP COLUMN foreign_currency;
ALTER TABLE incoming_documents DROP COLUMN fx_rate_micros;
ALTER TABLE invoices DROP COLUMN fx_rate_micros;
