package bookkeeping

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/chartscheme"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/ledger"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// Chart is how a shop's chart of accounts stands: set up or not, and the
// schemes it can start from.
type Chart struct {
	// Setup is nil until the shop sets its chart up.
	Setup *ledger.Setup
	// Schemes are the standard charts for the shop's country; an empty
	// chart is always possible too.
	Schemes []*chartscheme.Scheme
	// ResetBlockers say why the chart cannot be reset; none when it can
	// (or is not set up).
	ResetBlockers []ledger.ResetBlocker
}

// GetChartUseCase tells whether the chart is set up and what to start from.
type GetChartUseCase struct {
	db       *gorm.DB
	setups   ledger.SetupRepository
	settings settingsDomain.Repository
	profiles settingsDomain.CompanyProfileRepository
	reset    ChartResetStore
}

// WithReset has the chart tell what blocks resetting it.
func (uc *GetChartUseCase) WithReset(s ChartResetStore) *GetChartUseCase {
	uc.reset = s
	return uc
}

func NewGetChartUseCase(db *gorm.DB, setups ledger.SetupRepository, settings settingsDomain.Repository, profiles settingsDomain.CompanyProfileRepository) *GetChartUseCase {
	return &GetChartUseCase{db: db, setups: setups, settings: settings, profiles: profiles}
}

func (uc *GetChartUseCase) Execute(ctx context.Context) (Chart, error) {
	var out Chart
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		setup, err := uc.setups.Get(ctx)
		if err != nil {
			return err
		}
		shop, err := uc.settings.Get(ctx)
		if err != nil {
			return err
		}
		country, err := shopCountry(ctx, shop, uc.profiles)
		if err != nil {
			return err
		}
		out = Chart{Setup: setup, Schemes: chartscheme.ForCountry(country)}
		if setup != nil && uc.reset != nil {
			state, err := uc.reset.ChartState(ctx)
			if err != nil {
				return err
			}
			out.ResetBlockers = state.Blockers()
		}
		return nil
	})
	if err != nil {
		return Chart{}, fmt.Errorf("getChart: %w", err)
	}
	return out, nil
}

// SetUpChartUseCase creates a shop's ledger accounts once: one per role,
// plus the basic accounts of the chosen sections of scheme ("" for an
// empty chart).
type SetUpChartUseCase struct {
	db       *gorm.DB
	accounts ledger.Repository
	setups   ledger.SetupRepository
	settings settingsDomain.Repository
	outbox   eventrecord.Enqueuer
	revenue  *RevenueLinker
}

// WithRevenue links the shop's sales codes to the new chart's turnover
// accounts.
func (uc *SetUpChartUseCase) WithRevenue(l *RevenueLinker) *SetUpChartUseCase {
	uc.revenue = l
	return uc
}

func NewSetUpChartUseCase(db *gorm.DB, accounts ledger.Repository, setups ledger.SetupRepository, settings settingsDomain.Repository, outbox eventrecord.Enqueuer) *SetUpChartUseCase {
	return &SetUpChartUseCase{db: db, accounts: accounts, setups: setups, settings: settings, outbox: outbox}
}

func (uc *SetUpChartUseCase) Execute(ctx context.Context, scheme string, sections []string) ([]ledger.Account, error) {
	var out []ledger.Account
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		existing, err := uc.setups.Get(ctx)
		if err != nil {
			return err
		}
		if existing != nil {
			return ledger.ErrAlreadySetUp
		}
		shop, err := uc.settings.Get(ctx)
		if err != nil {
			return err
		}
		plan, err := ledger.Plan(scheme, sections, string(shop.Language))
		if err != nil {
			return err
		}
		tenantID := tenant.IDFromContext(ctx)
		for i := range plan {
			plan[i].TenantID = tenantID
		}
		if err := uc.accounts.CreateAll(ctx, plan); err != nil {
			return err
		}
		// Held: the shop checks the accounts the uses got before anything
		// is posted on them (ConfirmChartUseCase).
		if err := uc.setups.Save(ctx, ledger.Setup{TenantID: tenantID, Scheme: scheme, SetUpAt: time.Now().UTC(), Held: true}); err != nil {
			return err
		}
		if err := uc.revenue.Link(ctx); err != nil {
			return err
		}
		out = plan
		if sections == nil {
			sections = []string{}
		}
		return eventrecord.Record(ctx, uc.outbox, events.ChartSetUp, tenantID,
			eventrecord.Data{"scheme": scheme, "sections": sections, "accounts": len(plan)})
	})
	if err != nil {
		return nil, fmt.Errorf("setUpChart: %w", err)
	}
	return out, nil
}

// ListLedgerAccountsUseCase lists the shop's ledger accounts in order.
type ListLedgerAccountsUseCase struct {
	db       *gorm.DB
	accounts ledger.Repository
}

func NewListLedgerAccountsUseCase(db *gorm.DB, accounts ledger.Repository) *ListLedgerAccountsUseCase {
	return &ListLedgerAccountsUseCase{db: db, accounts: accounts}
}

func (uc *ListLedgerAccountsUseCase) Execute(ctx context.Context) ([]ledger.Account, error) {
	var out []ledger.Account
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.accounts.List(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listLedgerAccounts: %w", err)
	}
	return out, nil
}
