-- +goose Up

-- Finding a document's payment among all of a shop's bank transactions
-- (#269). A transaction's text -- counterparty, its IBAN, description and
-- the bank's reference -- is searched as letters and digits only, upper
-- case, so "2026-0042", "2026 0042" and "20260042" are one: the
-- expression the trigram index is built on (bank_transactions_text_trgm_idx).
CREATE OR REPLACE FUNCTION public.bank_transaction_text(name text, iban text, descr text, ref text) RETURNS text AS $$
  SELECT pg_catalog.upper(pg_catalog.regexp_replace($1 || $2 || $3 || $4, '[^[:alnum:]]', '', 'g'))
$$ LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT;

-- The shop's transactions whose text (bank_transaction_text) holds one of
-- the patterns, letters and digits already upper case, each at least 3
-- long (a shorter one has no trigram and is skipped). Row level security
-- keeps a LIKE from the trigram index (it is not leakproof), so this runs
-- the index-able part as its owner, outside the policies, and keeps to the
-- shop itself as they do (app.current_tenant; 'bypass_rls' for every shop,
-- unset for none); the caller's query still reads the rows under them.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.bank_transaction_text_ids(patterns text[]) RETURNS SETOF uuid
  LANGUAGE plpgsql STABLE STRICT SECURITY DEFINER ROWS 50
  SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
  scope text := current_setting('app.current_tenant', true);
  every_shop boolean := scope = 'bypass_rls';
  shop uuid;
  p text;
BEGIN
  IF coalesce(scope, '') = '' THEN
    RETURN;
  END IF;
  IF NOT every_shop THEN
    shop := scope::uuid;
  END IF;
  FOREACH p IN ARRAY patterns LOOP
    IF p ~ '^[[:alnum:]]{3,}$' THEN
      RETURN QUERY SELECT t.id FROM public.bank_transactions t
        WHERE (every_shop OR t.tenant_id = shop)
          AND public.bank_transaction_text(t.counterparty_name, t.counterparty_iban, t.description, t.bank_reference) LIKE '%' || p || '%';
    END IF;
  END LOOP;
END
$$;
-- +goose StatementEnd

-- Only the app's role runs them (as product search's functions): the
-- text search reads past the policies, so no other role may call it.
REVOKE ALL ON FUNCTION public.bank_transaction_text(text, text, text, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION public.bank_transaction_text_ids(text[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.bank_transaction_text(text, text, text, text) TO commerceos_app;
GRANT EXECUTE ON FUNCTION public.bank_transaction_text_ids(text[]) TO commerceos_app;

-- +goose Down
DROP FUNCTION IF EXISTS public.bank_transaction_text_ids(text[]);
DROP FUNCTION IF EXISTS public.bank_transaction_text(text, text, text, text);
