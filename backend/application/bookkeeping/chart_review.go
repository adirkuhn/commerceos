package bookkeeping

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ChartConfirmer ends the hold on posting a new chart starts with.
type ChartConfirmer interface {
	// Confirm: ledger.ErrNotSetUp without a chart, ledger.ErrChartConfirmed
	// when bookkeeping already started.
	Confirm(ctx context.Context, at time.Time) error
}

// BankLedgerLinker books the financial accounts that have no ledger
// account yet on one.
type BankLedgerLinker interface {
	LinkUnlinked(ctx context.Context) error
}

// ConfirmChartUseCase starts bookkeeping on a chart the shop set up: the
// shop checked which account each use books to, and from now on posting
// books documents (all of them, by the catch-up ChartConfirmed starts).
type ConfirmChartUseCase struct {
	db     *gorm.DB
	setups ChartConfirmer
	banks  BankLedgerLinker
	outbox eventrecord.Enqueuer
	now    func() time.Time
}

func NewConfirmChartUseCase(db *gorm.DB, setups ChartConfirmer, banks BankLedgerLinker, outbox eventrecord.Enqueuer, now func() time.Time) *ConfirmChartUseCase {
	return &ConfirmChartUseCase{db: db, setups: setups, banks: banks, outbox: outbox, now: now}
}

func (uc *ConfirmChartUseCase) Execute(ctx context.Context) error {
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if err := uc.setups.Confirm(ctx, uc.now().UTC()); err != nil {
			return err
		}
		if err := uc.banks.LinkUnlinked(ctx); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.ChartConfirmed, tenant.IDFromContext(ctx), eventrecord.Data{})
	})
	if err != nil {
		return fmt.Errorf("confirmChart: %w", err)
	}
	return nil
}

// ResetCounts is what a reset removed.
type ResetCounts struct {
	Accounts int
	Entries  int
}

// ChartResetStore reads what a reset would undo and does it.
type ChartResetStore interface {
	ChartState(ctx context.Context) (ledger.ResetState, error)
	// Reset removes, in the caller's transaction, the entries posted from
	// documents, the posting checks and problems, the links a chart setup
	// makes (VAT code revenue accounts, financial accounts' ledger
	// accounts), the accounts and the setup itself.
	Reset(ctx context.Context) (ResetCounts, error)
}

// ResetChartUseCase removes a chart so the shop can set it up again, as
// long as nothing but posting used it (ledger.ResetState). Documents stay;
// they are posted again once the new chart is confirmed.
type ResetChartUseCase struct {
	db     *gorm.DB
	setups ledger.SetupRepository
	store  ChartResetStore
	outbox eventrecord.Enqueuer
}

func NewResetChartUseCase(db *gorm.DB, setups ledger.SetupRepository, store ChartResetStore, outbox eventrecord.Enqueuer) *ResetChartUseCase {
	return &ResetChartUseCase{db: db, setups: setups, store: store, outbox: outbox}
}

func (uc *ResetChartUseCase) Execute(ctx context.Context) error {
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		setup, err := uc.setups.Get(ctx)
		if err != nil {
			return err
		}
		if setup == nil {
			return ledger.ErrNotSetUp
		}
		state, err := uc.store.ChartState(ctx)
		if err != nil {
			return err
		}
		if err := state.Check(); err != nil {
			return err
		}
		n, err := uc.store.Reset(ctx)
		if err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.ChartReset, tenant.IDFromContext(ctx),
			eventrecord.Data{"accounts": n.Accounts, "entries": n.Entries})
	})
	if err != nil {
		return fmt.Errorf("resetChart: %w", err)
	}
	return nil
}
