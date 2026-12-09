package bookkeeping

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// RoleChart is what the role use cases need of the chart of accounts.
type RoleChart interface {
	List(ctx context.Context) ([]ledger.Account, error)
	// AssignRole gives role r to account id, taking it off the account
	// that had it.
	AssignRole(ctx context.Context, r ledger.Role, id string) error
	// AccountsWithLines says which of ids have journal lines.
	AccountsWithLines(ctx context.Context, ids []string) (map[string]bool, error)
}

// RoleStatus is a role, the account that has it (nil when missing) and
// whether that account has journal lines.
type RoleStatus struct {
	ledger.RoleInfo
	Account *ledger.Account
	InUse   bool
}

// LedgerRolesUseCase lists the uses the books rely on and moves one to
// another account.
type LedgerRolesUseCase struct {
	db     *gorm.DB
	chart  RoleChart
	outbox eventrecord.Enqueuer
}

func NewLedgerRolesUseCase(db *gorm.DB, chart RoleChart, outbox eventrecord.Enqueuer) *LedgerRolesUseCase {
	return &LedgerRolesUseCase{db: db, chart: chart, outbox: outbox}
}

func (uc *LedgerRolesUseCase) statuses(ctx context.Context, chart []ledger.Account) ([]RoleStatus, error) {
	var held []string
	for _, a := range chart {
		if a.Role != "" {
			held = append(held, a.ID)
		}
	}
	used, err := uc.chart.AccountsWithLines(ctx, held)
	if err != nil {
		return nil, err
	}
	out := make([]RoleStatus, 0, len(ledger.AllRoles()))
	for _, r := range ledger.AllRoles() {
		s := RoleStatus{RoleInfo: r, Account: ledger.Holder(chart, r.Role)}
		if s.Account != nil {
			s.InUse = used[s.Account.ID]
		}
		out = append(out, s)
	}
	return out, nil
}

// List is every role in the order shown; none before the chart is set up.
func (uc *LedgerRolesUseCase) List(ctx context.Context) ([]RoleStatus, error) {
	var out []RoleStatus
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		chart, err := uc.chart.List(ctx)
		if err != nil || len(chart) == 0 {
			return err
		}
		out, err = uc.statuses(ctx, chart)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listLedgerRoles: %w", err)
	}
	return out, nil
}

// Assign gives role r to account id (see ledger.CheckRolePick).
func (uc *LedgerRolesUseCase) Assign(ctx context.Context, r ledger.Role, id string) (RoleStatus, error) {
	var out RoleStatus
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		chart, err := uc.chart.List(ctx)
		if err != nil {
			return err
		}
		if len(chart) == 0 {
			return ledger.ErrNotSetUp
		}
		holder := ledger.Holder(chart, r)
		inUse := false
		if holder != nil && holder.ID != id {
			used, err := uc.chart.AccountsWithLines(ctx, []string{holder.ID})
			if err != nil {
				return err
			}
			inUse = used[holder.ID]
		}
		if err := ledger.CheckRolePick(chart, r, id, inUse); err != nil {
			return err
		}
		if holder == nil || holder.ID != id {
			if err := uc.chart.AssignRole(ctx, r, id); err != nil {
				return err
			}
			data := eventrecord.Data{"role": string(r)}
			if holder != nil {
				data["previous_account_id"] = holder.ID
			}
			if err := eventrecord.Record(ctx, uc.outbox, events.LedgerRoleAssigned, id, data); err != nil {
				return err
			}
			if chart, err = uc.chart.List(ctx); err != nil {
				return err
			}
		}
		all, err := uc.statuses(ctx, chart)
		if err != nil {
			return err
		}
		for _, s := range all {
			if s.Role == r {
				out = s
			}
		}
		return nil
	})
	if err != nil {
		return RoleStatus{}, fmt.Errorf("assignLedgerRole: %w", err)
	}
	return out, nil
}
