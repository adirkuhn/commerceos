package db

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// lastNumberedMigration is the last migration of the numbered scheme,
// all from before this check (#180); newer ones are timestamped.
const lastNumberedMigration = 911

// uncheckedMigrations are the timestamped migrations from before this
// check (#180) that build an index without CONCURRENTLY, plus the one from
// before the check covered constraints (#224) that builds one through ADD
// CONSTRAINT … UNIQUE. They are never rewritten. The list is closed: never
// add to it. Every other migration, however it is stamped, must build an
// index on a table it does not create itself CONCURRENTLY, so production
// keeps taking writes while the index builds. (A cut-off at the newest
// migration let one stamped earlier but added later through unchecked,
// #210.)
var uncheckedMigrations = map[string]bool{
	"20261215200000_bank_transaction_sources.sql":                true,
	"20261216100000_party_dedupe.sql":                            true,
	"20261216110000_incoming_document_dedupe.sql":                true,
	"20261216120000_invoice_dedupe.sql":                          true,
	"20261216130000_payment_product_dedupe.sql":                  true,
	"20261216160000_invoice_sends_keep_email.sql":                true,
	"20261217090100_sales_orders_payment_method_idx.sql":         true,
	"20261217120000_sales_orders_date_paid_idx.sql":              true,
	"20261217150000_listing_external_ean.sql":                    true,
	"20261218090000_listing_for_sale_recheck.sql":                true,
	"20261218163100_rule_failed_activities_index.sql":            true,
	"20261218234500_customers_company_name_from_billing_idx.sql": true,
}

// indexChecked says whether the migration file name is held to the
// CONCURRENTLY rule.
func indexChecked(name string) bool {
	if uncheckedMigrations[name] {
		return false
	}
	version, _, _ := strings.Cut(name, "_")
	if n, err := strconv.Atoi(version); err == nil && len(version) < 14 && n <= lastNumberedMigration {
		return false
	}
	return true
}

var (
	createIndexRE = regexp.MustCompile(`(?is)\bCREATE\s+(?:UNIQUE\s+)?INDEX\s+(CONCURRENTLY\s+)?(?:IF\s+NOT\s+EXISTS\s+)?\S+\s+ON\s+(?:ONLY\s+)?([a-z0-9_."]+)`)
	createTableRE = regexp.MustCompile(`(?is)\bCREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?([a-z0-9_."]+)`)
	alterTableRE  = regexp.MustCompile(`(?is)\bALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?(?:ONLY\s+)?([a-z0-9_."]+)`)
	// ADD [CONSTRAINT name] UNIQUE|PRIMARY KEY, and whether USING INDEX
	// follows (a constraint over an index already built, which builds none).
	addKeyRE      = regexp.MustCompile(`(?is)\bADD\s+(?:CONSTRAINT\s+(?:"[^"]+"|\S+)\s+)?(UNIQUE|PRIMARY\s+KEY)\b(\s+USING\s+INDEX\b)?`)
	noTxRE        = regexp.MustCompile(`(?m)^--\s*\+goose\s+NO\s+TRANSACTION\s*$`)
	lineCommentRE = regexp.MustCompile(`(?m)--.*$`)
)

// indexProblems says what is wrong with the indexes of one migration's Up
// part: an index on an existing table built without CONCURRENTLY, or
// CONCURRENTLY without "-- +goose NO TRANSACTION" (Postgres refuses it in
// a transaction), or a UNIQUE or PRIMARY KEY constraint added to an
// existing table without USING INDEX, which builds its index in place and
// locks the table against writes meanwhile (#224). Constraints written in
// CREATE TABLE are on a new, empty table and fine.
func indexProblems(sql string) []string {
	noTx := noTxRE.MatchString(sql)
	up := sql
	if i := strings.Index(up, "+goose Down"); i >= 0 {
		up = up[:i]
	}
	up = lineCommentRE.ReplaceAllString(up, "")
	created := map[string]bool{}
	for _, m := range createTableRE.FindAllStringSubmatch(up, -1) {
		created[strings.ToLower(strings.Trim(m[1], `"`))] = true
	}
	var out []string
	for _, m := range createIndexRE.FindAllStringSubmatch(up, -1) {
		table := strings.ToLower(strings.Trim(m[2], `"`))
		switch {
		case m[1] == "" && !created[table]:
			out = append(out, "index on "+table+" is not built CONCURRENTLY")
		case m[1] != "" && !noTx:
			out = append(out, "CREATE INDEX CONCURRENTLY on "+table+" needs -- +goose NO TRANSACTION")
		}
	}
	for _, stmt := range strings.Split(up, ";") {
		alters := alterTableRE.FindAllStringSubmatchIndex(stmt, -1)
		for i, a := range alters {
			table := strings.ToLower(strings.Trim(stmt[a[2]:a[3]], `"`))
			end := len(stmt)
			if i+1 < len(alters) {
				end = alters[i+1][0]
			}
			if created[table] {
				continue
			}
			for _, k := range addKeyRE.FindAllStringSubmatch(stmt[a[1]:end], -1) {
				if k[2] == "" {
					kind := strings.ToUpper(strings.Join(strings.Fields(k[1]), " "))
					out = append(out, kind+" constraint on "+table+" builds its index in place: build it CONCURRENTLY and add the constraint USING INDEX")
				}
			}
		}
	}
	return out
}

func TestNewIndexMigrationsBuildConcurrently(t *testing.T) {
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	for _, f := range files {
		name := filepath.Base(f)
		if !indexChecked(name) {
			continue
		}
		sql, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range indexProblems(string(sql)) {
			t.Errorf("%s: %s (see CLAUDE.md, Index migrations)", name, p)
		}
	}
}

func TestIndexProblems(t *testing.T) {
	for name, tc := range map[string]struct {
		sql  string
		want int
	}{
		"a plain index on an existing table":  {"-- +goose Up\nCREATE INDEX a_idx ON orders (tenant_id);\n-- +goose Down\nDROP INDEX a_idx;", 1},
		"a unique index on an existing table": {"-- +goose Up\nCREATE UNIQUE INDEX IF NOT EXISTS a_idx ON orders (x);", 1},
		"concurrently, outside a transaction": {"-- +goose NO TRANSACTION\n-- +goose Up\nCREATE INDEX CONCURRENTLY IF NOT EXISTS a_idx ON orders (x);\n-- +goose Down\nDROP INDEX CONCURRENTLY IF EXISTS a_idx;", 0},
		"concurrently in a transaction":       {"-- +goose Up\nCREATE INDEX CONCURRENTLY a_idx ON orders (x);", 1},
		"an index on a table it creates":      {"-- +goose Up\nCREATE TABLE things (id uuid);\nCREATE INDEX things_idx ON things (id);", 0},
		"an index named only in a comment":    {"-- +goose Up\n-- CREATE INDEX a_idx ON orders (x)\nALTER TABLE orders ADD COLUMN y int;", 0},
		"an index only in Down":               {"-- +goose Up\nDROP INDEX a_idx;\n-- +goose Down\nCREATE INDEX a_idx ON orders (x);", 0},
		// #224: a UNIQUE or PRIMARY KEY constraint builds an index too.
		"a unique constraint on an existing table":    {"-- +goose Up\nALTER TABLE orders ADD CONSTRAINT orders_x_key UNIQUE (tenant_id, x);", 1},
		"a primary key on an existing table":          {"-- +goose Up\nALTER TABLE IF EXISTS ONLY orders\n  ADD CONSTRAINT orders_pkey PRIMARY KEY (id);", 1},
		"an unnamed unique constraint":                {"-- +goose Up\nALTER TABLE orders ADD UNIQUE (x);", 1},
		"a unique constraint among other changes":     {"-- +goose Up\nALTER TABLE orders ADD COLUMN y int,\n  ADD CONSTRAINT orders_y_key UNIQUE (y);", 1},
		"a unique constraint inside a DO block":       {"-- +goose Up\nDO $$ BEGIN\n  ALTER TABLE orders ADD CONSTRAINT orders_x_key UNIQUE (x);\nEND $$;", 1},
		"a unique constraint using a built index":     {"-- +goose Up\nALTER TABLE orders ADD CONSTRAINT orders_x_key UNIQUE USING INDEX orders_x_idx;", 0},
		"a primary key using a built index":           {"-- +goose Up\nALTER TABLE orders ADD CONSTRAINT orders_pkey PRIMARY KEY USING INDEX orders_id_idx;", 0},
		"a unique constraint on a table it creates":   {"-- +goose Up\nCREATE TABLE things (id uuid, x int);\nALTER TABLE things ADD CONSTRAINT things_x_key UNIQUE (x);", 0},
		"inline constraints in CREATE TABLE":          {"-- +goose Up\nCREATE TABLE things (id uuid PRIMARY KEY, x int UNIQUE, CONSTRAINT things_y UNIQUE (id, x));", 0},
		"a foreign key or check constraint":           {"-- +goose Up\nALTER TABLE orders ADD CONSTRAINT orders_fk FOREIGN KEY (x) REFERENCES things (id), ADD CONSTRAINT orders_ck CHECK (x > 0);", 0},
		"a unique constraint only in Down":            {"-- +goose Up\nALTER TABLE orders DROP CONSTRAINT orders_x_key;\n-- +goose Down\nALTER TABLE orders ADD CONSTRAINT orders_x_key UNIQUE (x);", 0},
		"a unique constraint named only in a comment": {"-- +goose Up\n-- ALTER TABLE orders ADD CONSTRAINT orders_x_key UNIQUE (x)\nALTER TABLE orders ADD COLUMN y int;", 0},
	} {
		t.Run(name, func(t *testing.T) {
			if got := indexProblems(tc.sql); len(got) != tc.want {
				t.Errorf("problems = %v, want %d", got, tc.want)
			}
		})
	}
}

// QA3 (#210): a migration stamped before the newest one, added later, is
// checked too; only the closed list from before the check is not.
func TestIndexChecked(t *testing.T) {
	for name, want := range map[string]bool{
		"20261218235900_late_index.sql":                              true,
		"20261210000000_older_stamp.sql":                             true,
		"20270101000000_next_year.sql":                               true,
		"912_numbered_after_the_last.sql":                            true,
		"911_delivery_payout_payments.sql":                           false,
		"001_initial.sql":                                            false,
		"20261218234500_customers_company_name_from_billing_idx.sql": false,
		"20261215200000_bank_transaction_sources.sql":                false,
	} {
		if got := indexChecked(name); got != want {
			t.Errorf("indexChecked(%s) = %v, want %v", name, got, want)
		}
	}
}
