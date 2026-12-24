// Command move-private-files moves business documents saved in the public
// media bucket (before private storage existed) into the private one:
// incoming documents and their thumbnails, external invoice originals,
// purchase order documents, receiving invoices, courier payout proofs and
// discard photos. Product media, theme assets and email images stay.
//
// Each file is copied server side under the same key, then its row is
// pointed at the private copy in a transaction of the row's tenant, with
// the entity's *_made_private event. The app reads both kinds of rows, so
// it keeps working before, during and after a run. Rows already private
// are skipped: running it again is harmless.
//
// Usage (DB_DSN and the S3_* settings as the API's):
//
//	move-private-files                          # dry run: count only
//	move-private-files -apply                   # copy and update the rows
//	move-private-files -apply -archive-public   # also take the public copies away
//
// -archive-public moves a public copy into the private bucket under
// old-public/ (kept, never served, nothing deleted), only once its row points at the
// private one (from this run or an earlier one) and no row anywhere still
// points at the public copy.
package main

import (
	"context"
	"flag"
	"log"
	"os"

	appstoredfiles "github.com/adirkuhn/commerceos/application/storedfiles"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/storage"
	"github.com/adirkuhn/commerceos/internal/config"
	"github.com/adirkuhn/commerceos/internal/db"
)

func main() {
	apply := flag.Bool("apply", false, "copy the files and update the rows (default: dry run, count only)")
	archivePublic := flag.Bool("archive-public", false, "with -apply: move the public copies of files whose rows point at the private copy into the private bucket under old-public/")
	batch := flag.Int("batch", appstoredfiles.DefaultBatchSize, "rows listed at a time")
	flag.Parse()
	if *archivePublic && !*apply {
		log.Fatal("-archive-public needs -apply")
	}

	cfg := config.Load()
	gormDB, err := db.Open(cfg.DBDsn, 5)
	if err != nil {
		log.Fatalf("db connect: %v", err)
	}
	stores, err := storage.FromConfig(cfg)
	if err != nil {
		log.Fatalf("storage: %v", err)
	}
	uc := appstoredfiles.NewMoveUseCase(gormDB, repositories.NewStoredFileRefRepo(gormDB), stores.Mover, repositories.NewOutboxRepository(gormDB))

	opts := appstoredfiles.Options{Apply: *apply, ArchivePublic: *archivePublic, BatchSize: *batch}
	report, err := uc.Execute(context.Background(), opts)
	if report != nil {
		writeReport(os.Stdout, report, opts)
	}
	if err != nil {
		log.Fatalf("move-private-files: %v", err)
	}
}
