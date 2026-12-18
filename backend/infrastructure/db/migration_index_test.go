package db

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// lastUncheckedMigration is the newest migration from before this check
// (#180). Older ones are never rewritten; every newer one that builds an
// index on a table it does not create itself must build it CONCURRENTLY,
// so production keeps taking writes while the index builds.
const lastUncheckedMigration = "20261219100000"

var (
	createIndexRE = regexp.MustCompile(`(?is)\bCREATE\s+(?:UNIQUE\s+)?INDEX\s+(CONCURRENTLY\s+)?(?:IF\s+NOT\s+EXISTS\s+)?\S+\s+ON\s+(?:ONLY\s+)?([a-z0-9_."]+)`)
	createTableRE = regexp.MustCompile(`(?is)\bCREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?([a-z0-9_."]+)`)
	noTxRE        = regexp.MustCompile(`(?m)^--\s*\+goose\s+NO\s+TRANSACTION\s*$`)
	lineCommentRE = regexp.MustCompile(`(?m)--.*$`)
)

// indexProblems says what is wrong with the indexes of one migration's Up
// part: an index on an existing table built without CONCURRENTLY, or
// CONCURRENTLY without "-- +goose NO TRANSACTION" (Postgres refuses it in
// a transaction).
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
	return out
}

func TestNewIndexMigrationsBuildConcurrently(t *testing.T) {
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	for _, f := range files {
		name := filepath.Base(f)
		version, _, _ := strings.Cut(name, "_")
		if len(version) != len(lastUncheckedMigration) || version <= lastUncheckedMigration {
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
	} {
		t.Run(name, func(t *testing.T) {
			if got := indexProblems(tc.sql); len(got) != tc.want {
				t.Errorf("problems = %v, want %d", got, tc.want)
			}
		})
	}
}
