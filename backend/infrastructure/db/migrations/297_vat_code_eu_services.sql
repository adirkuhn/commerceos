-- +goose Up

-- Shops set up with the Dutch VAT codes before EU services had a code of
-- their own (sales_eu_services, listed apart on the EU sales listing) get
-- it now, after their other codes, named as domain/vat's seed names it in
-- the shop's language. A shop that has the code keeps its own.
SELECT set_config('app.current_tenant', 'bypass_rls', true);

INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, active, position)
SELECT eu.tenant_id, 'sales_eu_services',
       CASE s.language
           WHEN 'nl' THEN 'Btw verlegd (EU-diensten)'
           WHEN 'pt-BR' THEN 'IVA revertido (serviços UE)'
           ELSE 'VAT reverse-charged (EU services)'
       END,
       'sales', 0, '["3b"]', TRUE,
       (SELECT MAX(position) + 1 FROM vat_codes v WHERE v.tenant_id = eu.tenant_id)
FROM vat_codes eu
LEFT JOIN tenant_settings s ON s.tenant_id = eu.tenant_id
WHERE eu.key = 'sales_eu'
  AND NOT EXISTS (SELECT 1 FROM vat_codes v WHERE v.tenant_id = eu.tenant_id AND v.key = 'sales_eu_services');

-- +goose Down
-- The code stays: invoices may carry it by now.
SELECT 1;
