// Command purgetenant deletes a throwaway end-to-end test shop: every row in
// every table with a tenant_id column, its outbox messages, its settings row
// and its stored files. It refuses any shop not marked is_test, so it can
// never touch a real shop.
//
// It connects with OWNER_DB_DSN, the database owner's connection string: a
// purge turns the books' append-only triggers off for its own transaction.
// Files are removed through the configured storage (STORAGE_DRIVER etc.),
// so run it where the API runs (docker exec into the backend container).
//
// Usage:
//
//	OWNER_DB_DSN=... purgetenant [-dry-run] [-keep-files] <tenant-id>
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"

	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/storage"
	"github.com/adirkuhn/commerceos/internal/config"
	"github.com/adirkuhn/commerceos/internal/db"
)

func main() {
	dryRun := flag.Bool("dry-run", false, "only count what would be deleted")
	keepFiles := flag.Bool("keep-files", false, "leave the shop's stored files")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("usage: purgetenant [-dry-run] [-keep-files] <tenant-id>")
	}
	tenantID := flag.Arg(0)

	cfg := config.Load()
	dsn := os.Getenv("OWNER_DB_DSN")
	if dsn == "" {
		log.Fatal("OWNER_DB_DSN is required: the database owner's connection string")
	}
	conn, err := db.Open(dsn, 2)
	if err != nil {
		log.Fatalf("db connect: %v", err)
	}
	ctx := context.Background()
	report, err := repositories.NewTestTenantRepo(conn).Purge(ctx, tenantID, *dryRun)
	if err != nil {
		log.Fatalf("purge: %v", err)
	}
	tables := make([]string, 0, len(report.Tables))
	for name := range report.Tables {
		tables = append(tables, name)
	}
	sort.Strings(tables)
	for _, name := range tables {
		fmt.Printf("%-40s %d\n", name, report.Tables[name])
	}
	verb := "deleted"
	if *dryRun {
		verb = "would delete"
	}
	fmt.Printf("%s %d rows in %d tables\n", verb, report.Rows, len(tables))
	if *dryRun || *keepFiles {
		return
	}
	files, err := storage.FromConfig(cfg)
	if err != nil {
		log.Fatalf("storage: %v", err)
	}
	if err := files.DeleteTenant(ctx, tenantID); err != nil {
		log.Fatalf("delete files: %v", err)
	}
	fmt.Println("deleted stored files")
}
