-- +goose Up

-- A payout from a payment provider is booked as gross, fee and net: the
-- bank transaction moves the net amount from the provider account, and a
-- transaction on the provider account books the fee it kept on the
-- payment fees role. payout_of ties that fee transaction to the payout it
-- belongs to, so undoing the payout removes it.
ALTER TABLE bank_transactions ADD COLUMN payout_of UUID;
ALTER TABLE bank_transactions ADD CONSTRAINT bank_transactions_payout_of_fkey
    FOREIGN KEY (tenant_id, payout_of) REFERENCES bank_transactions (tenant_id, id) ON DELETE RESTRICT;
ALTER TABLE bank_transactions ADD CONSTRAINT bank_transactions_payout_of_manual
    CHECK (payout_of IS NULL OR source = 'manual');
CREATE UNIQUE INDEX bank_transactions_payout_of_idx ON bank_transactions (payout_of) WHERE payout_of IS NOT NULL;

-- The payment fees role for charts set up before it: an RGS chart's own
-- bank costs account when it has one free, else a new account on the
-- first free number.
SELECT set_config('app.current_tenant', 'bypass_rls', true);

UPDATE ledger_accounts SET role = 'payment_fees'
WHERE id IN (
    SELECT DISTINCT ON (a.tenant_id) a.id
    FROM ledger_accounts a
    WHERE a.taxonomy = 'WBedAdlBan' AND a.role = ''
      AND NOT EXISTS (SELECT 1 FROM ledger_accounts h WHERE h.tenant_id = a.tenant_id AND h.role = 'payment_fees')
    ORDER BY a.tenant_id, a.code);

INSERT INTO ledger_accounts (tenant_id, code, name, type, taxonomy, role, position)
SELECT s.tenant_id,
       (SELECT MIN(n) FROM generate_series(base.code, base.code + 100000) n
         WHERE NOT EXISTS (SELECT 1 FROM ledger_accounts x WHERE x.tenant_id = s.tenant_id AND x.code = n::text))::text,
       CASE WHEN s.scheme = 'nl-rgs-3.8' THEN 'Bankkosten'
            WHEN ts.language = 'nl' THEN 'Betaalkosten'
            WHEN ts.language = 'pt-BR' THEN 'Tarifas de pagamento'
            ELSE 'Payment fees' END,
       'expenses',
       CASE WHEN s.scheme = 'nl-rgs-3.8' THEN 'WBedAdlBan' ELSE '' END,
       'payment_fees',
       COALESCE((SELECT MAX(position) + 1 FROM ledger_accounts p WHERE p.tenant_id = s.tenant_id), 0)
FROM chart_setups s
CROSS JOIN LATERAL (SELECT CASE WHEN s.scheme = 'nl-rgs-3.8' THEN 4210040 ELSE 4960 END AS code) base
LEFT JOIN tenant_settings ts ON ts.tenant_id = s.tenant_id
WHERE EXISTS (SELECT 1 FROM ledger_accounts c WHERE c.tenant_id = s.tenant_id)
  AND NOT EXISTS (SELECT 1 FROM ledger_accounts h WHERE h.tenant_id = s.tenant_id AND h.role = 'payment_fees');

-- +goose Down
SELECT set_config('app.current_tenant', 'bypass_rls', true);
-- The accounts stay (an RGS chart may have had its own before); the role
-- comes off.
UPDATE ledger_accounts SET role = '' WHERE role = 'payment_fees';
DROP INDEX bank_transactions_payout_of_idx;
ALTER TABLE bank_transactions DROP CONSTRAINT bank_transactions_payout_of_manual;
ALTER TABLE bank_transactions DROP CONSTRAINT bank_transactions_payout_of_fkey;
ALTER TABLE bank_transactions DROP COLUMN payout_of;
