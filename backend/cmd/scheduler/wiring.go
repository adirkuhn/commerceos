package main

import (
	"context"
	"log"

	invapp "github.com/adirkuhn/commerceos/application/inventory"
	pmsapp "github.com/adirkuhn/commerceos/application/pms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/storage"
	"github.com/adirkuhn/commerceos/internal/config"
)

// costLedgerRecorderAdapter bridges application/inventory's local
// costLedgerRecorder interface to application/pms's real
// RecordCostLedgerMovementUseCase -- lives here (not in either application
// package) because application/pms already imports application/inventory
// (see application/pms/recalculate_cost_prices.go's doc comment), so the
// reverse import would cycle.
type costLedgerRecorderAdapter struct {
	uc *pmsapp.RecordCostLedgerMovementUseCase
}

func (a costLedgerRecorderAdapter) Execute(ctx context.Context, in invapp.CostLedgerMovementInput) error {
	return a.uc.Execute(ctx, pmsapp.RecordCostLedgerMovementInput{
		SKUID: in.SKUID, QuantityDelta: in.QuantityDelta,
		SourceType:    pmsDomain.SKUCostPriceLedgerSourceType(in.SourceType),
		ReferenceType: in.ReferenceType, ReferenceID: in.ReferenceID, OccurredAt: in.OccurredAt,
	})
}

// buildFileStores mirrors cmd/api/main.go's helper of the same name —
// each binary wires its own dependencies (no shared main-package library
// between commands), matching this codebase's existing convention.
func buildFileStores(cfg config.Config) storage.Stores {
	s, err := storage.FromConfig(cfg)
	if err != nil {
		log.Fatalf("%v", err)
	}
	return s
}
