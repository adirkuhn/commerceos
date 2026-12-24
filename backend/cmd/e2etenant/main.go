// Command e2etenant creates a throwaway shop for the end-to-end tests: a
// tenant_settings row with is_test set, which only the database owner can
// set (migration 309). It prints the new tenant id; Playwright signs its
// tokens for that id and purges the shop afterwards with cmd/purgetenant.
//
// It connects with OWNER_DB_DSN, the database owner's connection string --
// never the application role -- so the API has no way to make a test shop.
//
// Usage:
//
//	OWNER_DB_DSN=... e2etenant create            # new random id
//	OWNER_DB_DSN=... e2etenant create -id <uuid>
//	OWNER_DB_DSN=... e2etenant create -timezone Europe/Amsterdam
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/google/uuid"

	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/db"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "create" {
		log.Fatal("usage: e2etenant create [-id <uuid>] [-timezone <zone>]")
	}
	fs := flag.NewFlagSet("create", flag.ExitOnError)
	id := fs.String("id", "", "tenant id to use (default: a new random one)")
	zone := fs.String("timezone", "", "the shop's IANA timezone (default: none chosen, as a new shop)")
	_ = fs.Parse(os.Args[2:])
	if *zone != "" {
		if _, err := time.LoadLocation(*zone); err != nil {
			log.Fatalf("-timezone: %v", err)
		}
	}

	dsn := os.Getenv("OWNER_DB_DSN")
	if dsn == "" {
		log.Fatal("OWNER_DB_DSN is required: the database owner's connection string")
	}
	tenantID := *id
	if tenantID == "" {
		tenantID = uuid.NewString()
	}
	if _, err := uuid.Parse(tenantID); err != nil {
		log.Fatalf("-id: %v", err)
	}
	conn, err := db.Open(dsn, 2)
	if err != nil {
		log.Fatalf("db connect: %v", err)
	}
	if err := repositories.NewTestTenantRepo(conn).Create(context.Background(), tenantID, *zone); err != nil {
		log.Fatalf("create test shop: %v", err)
	}
	fmt.Println(tenantID)
}
