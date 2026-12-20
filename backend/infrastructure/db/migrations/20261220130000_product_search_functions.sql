-- +goose Up

-- Product search (ProductRepo.List, the admin's and the phone app's
-- /pms/products?search=) found each product through a sequential read of
-- the shop's products, evaluating every match per row. The trigram indexes
-- cannot help as long as the search runs under row level security:
-- Postgres only uses an index for a condition it may evaluate before the
-- policy's, i.e. a leakproof one, and ILIKE and pg_trgm's operators are
-- not. These functions run the index-able part of the search as their
-- owner, outside the policies, and keep to the shop themselves: they read
-- app.current_tenant as the policies do ('bypass_rls' for every shop,
-- unset for none). They only return ids: the caller's query, under the
-- policies, still reads the products themselves.

-- A product's translated names (translations: {"<lang>": {"name": ...}}),
-- unaccented, as a JSON array's text (["Kaasbroodje", "Cheese bread"]):
-- the expression the translated-name trigram index is built on. One
-- expression, so Postgres inlines it: a function reading the names one by
-- one costs a hundred times more per product when a search rechecks rows.
CREATE OR REPLACE FUNCTION public.product_translation_names(jsonb) RETURNS text AS $$
  SELECT public.immutable_unaccent(pg_catalog.jsonb_path_query_array($1, '$.*.name')::text)
$$ LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT;

-- The shop's products with a SKU whose code, barcode or scale code, or a
-- barcode or scale code alias of it, contains code (case-insensitive; a
-- code shorter than 3 characters: starts with it).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.product_code_search_ids(code text) RETURNS SETOF uuid
  LANGUAGE plpgsql STABLE STRICT SECURITY DEFINER ROWS 20
  SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
  scope text := current_setting('app.current_tenant', true);
  every_shop boolean := scope = 'bypass_rls';
  shop uuid;
  pattern text := CASE WHEN code ~ '[[:alnum:]]{3}' THEN '%' || code || '%' ELSE code || '%' END;
BEGIN
  IF coalesce(scope, '') = '' THEN
    RETURN;
  END IF;
  IF NOT every_shop THEN
    shop := scope::uuid;
  END IF;
  -- One statement per index, so each reads its own.
  RETURN QUERY SELECT v.product_id FROM public.skus s JOIN public.variants v ON v.id = s.variant_id
    WHERE (every_shop OR s.tenant_id = shop) AND s.sku_code ILIKE pattern;
  RETURN QUERY SELECT v.product_id FROM public.skus s JOIN public.variants v ON v.id = s.variant_id
    WHERE (every_shop OR s.tenant_id = shop) AND s.barcode ILIKE pattern;
  RETURN QUERY SELECT v.product_id FROM public.skus s JOIN public.variants v ON v.id = s.variant_id
    WHERE (every_shop OR s.tenant_id = shop) AND s.scale_code ILIKE pattern;
  RETURN QUERY SELECT v.product_id FROM public.barcode_aliases a
      JOIN public.skus s ON s.id = a.sku_id JOIN public.variants v ON v.id = s.variant_id
    WHERE (every_shop OR a.tenant_id = shop) AND a.code ILIKE pattern;
  RETURN QUERY SELECT v.product_id FROM public.scale_code_aliases a
      JOIN public.skus s ON s.id = a.sku_id JOIN public.variants v ON v.id = s.variant_id
    WHERE (every_shop OR a.tenant_id = shop) AND a.code ILIKE pattern;
END
$$;
-- +goose StatementEnd

-- The shop's products one word of a search matches, accent- and
-- case-insensitively: in the name, the slug or a translated name, or a
-- code (product_code_search_ids). A word with 3 letters or digits in a row
-- matches anywhere in the text; a shorter one ("gr", "a") has no trigram
-- of its own, so it matches at the start of a word (the start of the text,
-- or after a space, a hyphen or a quote: translated names are read as a
-- JSON array).
--
-- A word of 4 characters or more that matches nothing that way is taken
-- for a typo: it then matches names close to it, the whole name
-- (similarity, "Wigdet" finds "Widget") or one of its words (word
-- similarity, "aplpe" finds "Green apples"; the strict form, comparing
-- whole words, keeps "pao" from finding "Feijão preto" through its "ao").
-- Only then: a word found as typed does not also bring every name that
-- merely looks like it ("apple" is not "apricots"), and the close-name
-- read, the costly one, only runs when needed. The thresholds are set
-- here, on the operators the trigram index serves.
--
-- One statement per index, so each reads its own; a match may come back
-- more than once.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.product_search_ids(word text) RETURNS SETOF uuid
  LANGUAGE plpgsql STABLE STRICT SECURITY DEFINER ROWS 100
  SET search_path = pg_catalog, public, pg_temp
  SET pg_trgm.similarity_threshold = 0.25
  SET pg_trgm.word_similarity_threshold = 0.3
AS $$
DECLARE
  scope text := current_setting('app.current_tenant', true);
  every_shop boolean := scope = 'bypass_rls';
  shop uuid;
  plain text := public.immutable_unaccent(word);
  inside text := '%' || public.immutable_unaccent(word) || '%';
  starts text := public.immutable_unaccent(word) || '%';
  after_space text := '% ' || public.immutable_unaccent(word) || '%';
  after_hyphen text := '%-' || public.immutable_unaccent(word) || '%';
  after_quote text := '%"' || public.immutable_unaccent(word) || '%';
  matched boolean := false;
BEGIN
  IF coalesce(scope, '') = '' THEN
    RETURN;
  END IF;
  IF NOT every_shop THEN
    shop := scope::uuid;
  END IF;
  IF plain !~ '[[:alnum:]]{3}' THEN
    RETURN QUERY SELECT p.id FROM public.products p
      WHERE (every_shop OR p.tenant_id = shop)
        AND (public.immutable_unaccent(p.name) ILIKE starts OR public.immutable_unaccent(p.name) ILIKE after_space
          OR public.immutable_unaccent(p.name) ILIKE after_hyphen);
    RETURN QUERY SELECT p.id FROM public.products p
      WHERE (every_shop OR p.tenant_id = shop)
        AND (public.immutable_unaccent(p.slug) ILIKE starts OR public.immutable_unaccent(p.slug) ILIKE after_hyphen);
    RETURN QUERY SELECT p.id FROM public.products p
      WHERE (every_shop OR p.tenant_id = shop)
        AND (public.product_translation_names(p.translations) ILIKE after_quote
          OR public.product_translation_names(p.translations) ILIKE after_space
          OR public.product_translation_names(p.translations) ILIKE after_hyphen);
    RETURN QUERY SELECT public.product_code_search_ids(word);
    RETURN;
  END IF;

  RETURN QUERY SELECT p.id FROM public.products p
    WHERE (every_shop OR p.tenant_id = shop) AND public.immutable_unaccent(p.name) ILIKE inside;
  matched := matched OR FOUND;
  RETURN QUERY SELECT p.id FROM public.products p
    WHERE (every_shop OR p.tenant_id = shop) AND public.immutable_unaccent(p.slug) ILIKE inside;
  matched := matched OR FOUND;
  RETURN QUERY SELECT p.id FROM public.products p
    WHERE (every_shop OR p.tenant_id = shop) AND public.product_translation_names(p.translations) ILIKE inside;
  matched := matched OR FOUND;
  RETURN QUERY SELECT public.product_code_search_ids(word);
  matched := matched OR FOUND;
  IF NOT matched AND length(plain) >= 4 THEN
    RETURN QUERY SELECT p.id FROM public.products p
      WHERE (every_shop OR p.tenant_id = shop)
        AND (public.immutable_unaccent(p.name) % plain
          OR (plain <% public.immutable_unaccent(p.name)
            AND strict_word_similarity(plain, public.immutable_unaccent(p.name)) >= 0.15));
  END IF;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.product_code_search_ids(text) FROM PUBLIC;
REVOKE ALL ON FUNCTION public.product_search_ids(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.product_code_search_ids(text) TO commerceos_app;
GRANT EXECUTE ON FUNCTION public.product_search_ids(text) TO commerceos_app;

-- +goose Down
DROP FUNCTION IF EXISTS public.product_search_ids(text);
DROP FUNCTION IF EXISTS public.product_code_search_ids(text);
DROP FUNCTION IF EXISTS public.product_translation_names(jsonb);
