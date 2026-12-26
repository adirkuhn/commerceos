package repositories

import (
	"regexp"
	"strings"

	"gorm.io/gorm/clause"
)

// productSearch is a product list's search text, as a fuzzy finder reads
// it: split on whitespace, every word must match the product somewhere
// (its name, slug or a translated name anywhere, accent- and
// case-insensitive; a code of one of its SKUs; or, for typos, a name
// close to the word), in any order.
//
// Each word's matching products come from product_search_ids
// (20261220130000_product_search_functions.sql), which reads them through
// the trigram indexes: under row level security Postgres would not use
// those indexes for the matches themselves (ILIKE and pg_trgm's operators
// are not leakproof), only for comparing ids. One query lists, one counts,
// whatever the number of words; each word is looked up once per query.
type productSearch struct {
	query string   // the words, joined by single spaces
	words []string // distinct, case-insensitively
}

// newProductSearch returns nil for a missing or blank search.
func newProductSearch(search *string) *productSearch {
	if search == nil {
		return nil
	}
	fields := strings.Fields(*search)
	if len(fields) == 0 {
		return nil
	}
	s := &productSearch{query: strings.Join(fields, " ")}
	seen := map[string]bool{}
	for _, w := range fields {
		if key := strings.ToLower(w); !seen[key] {
			seen[key] = true
			s.words = append(s.words, w)
		}
	}
	return s
}

// where is the condition a product must meet: every word matches it.
func (s *productSearch) where() (string, []any) {
	conds := make([]string, len(s.words))
	args := make([]any, len(s.words))
	for i, w := range s.words {
		conds[i] = "products.id IN (SELECT public.product_search_ids(?))"
		args[i] = w
	}
	return strings.Join(conds, " AND "), args
}

// orderBy ranks the matches, best first:
//
//  0. a SKU code, barcode, scale code or alias contains the whole search
//     (a scan or a typed code is what the search is about, however close
//     another product's name happens to be);
//  1. the name starts with the search;
//  2. every word starts a word of the name;
//  3. the rest (a word inside a word, in the slug, a translated name or a
//     code; or a typo: product_search_ids only reads a word as a typo when
//     it matches nothing as typed, so a typo's matches never compete with
//     matches as typed);
//
// then by how close the name is to the search, then by name.
func (s *productSearch) orderBy() clause.Expr {
	wordStarts := make([]string, len(s.words))
	vars := []any{s.query, s.query + "%"}
	for i, w := range s.words {
		wordStarts[i] = `immutable_unaccent(products.name) ~* ('\m' || immutable_unaccent(?))`
		vars = append(vars, regexp.QuoteMeta(w))
	}
	vars = append(vars, s.query)
	return clause.Expr{
		SQL: "CASE WHEN products.id IN (SELECT public.product_code_search_ids(?)) THEN 0 " +
			"WHEN immutable_unaccent(products.name) ILIKE immutable_unaccent(?) THEN 1 " +
			"WHEN " + strings.Join(wordStarts, " AND ") + " THEN 2 " +
			"ELSE 3 END, " +
			"similarity(immutable_unaccent(products.name), immutable_unaccent(?)) DESC, products.name ASC",
		Vars:               vars,
		WithoutParentheses: true,
	}
}
