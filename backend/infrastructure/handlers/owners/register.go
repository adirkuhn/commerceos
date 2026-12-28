package owners

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appowners "github.com/adirkuhn/commerceos/application/owners"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// Register mounts the owners API on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer) {
	Mount(rg, NewHandler(NewService(db, outbox)))
}

// NewService wires application/owners; it is also the year close's
// periods.Distribution.
func NewService(db *gorm.DB, outbox eventrecord.Enqueuer) *appowners.Service {
	return appowners.NewService(appowners.Deps{DB: db, Store: repositories.NewOwnersRepo(db), Chart: repositories.NewLedgerRepo(db),
		Years: repositories.NewPeriodsRepo(db), Balances: repositories.NewJournalRepo(db), Outbox: outbox})
}
