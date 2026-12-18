-- +goose Up

-- immutable_unaccent() (077_pg_trgm_extension.sql) called unaccent and its
-- dictionary by bare name. Autovacuum's analyze runs with an empty
-- search_path, so evaluating the trigram index expressions failed
-- ("function unaccent(unknown, text) does not exist") and products,
-- customers, suppliers and sales_orders were never analysed.
--
-- Same signature, flags and result, only schema-qualified names, looked up
-- from wherever the unaccent extension lives. No SET search_path on the
-- function: that would stop Postgres inlining it, and the trigram indexes
-- need the inlined form. Existing indexes stay valid (same function OID,
-- same output) and the previous image works unchanged.
-- +goose StatementBegin
DO $$
DECLARE
  ext_schema text;
BEGIN
  SELECT n.nspname INTO STRICT ext_schema
    FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace
   WHERE e.extname = 'unaccent';
  EXECUTE format(
    'CREATE OR REPLACE FUNCTION public.immutable_unaccent(text) RETURNS text AS '
    '$f$ SELECT %1$I.unaccent(%2$L::pg_catalog.regdictionary, $1) $f$ '
    'LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT',
    ext_schema, quote_ident(ext_schema) || '.unaccent');
END
$$;
-- +goose StatementEnd

-- +goose Down
CREATE OR REPLACE FUNCTION immutable_unaccent(text) RETURNS text AS $$
  SELECT unaccent('unaccent', $1)
$$ LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT;
