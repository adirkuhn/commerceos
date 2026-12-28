package incometax

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appincometax "github.com/adirkuhn/commerceos/application/incometax"
	ownershandler "github.com/adirkuhn/commerceos/infrastructure/handlers/owners"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// Register mounts the income-tax API on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer) {
	taxRepo := repositories.NewIncomeTaxRepo(db)
	Mount(rg, NewHandler(appincometax.NewService(appincometax.Deps{DB: db, Splits: ownershandler.NewService(db, outbox),
		Store: taxRepo, Settings: taxRepo, Assets: repositories.NewFixedAssetRepo(db),
		Chart: repositories.NewLedgerRepo(db), Books: repositories.NewJournalRepo(db), Outbox: outbox})))
}
