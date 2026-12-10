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
	// AccountsWithOwnLines says which of ids have journal lines other
	// than those posting made from documents (and their reversals):
	// entries made by hand, opening balances, imports, year closing.
	AccountsWithOwnLines(ctx context.Context, ids []string) (map[string]bool, error)
}

// RoleRebooker has the documents posted on an account booked again by
// the next catch-up, so their entries move with a use.
type RoleRebooker interface {
	ForgetAutoPostedOn(ctx context.Context, accountID string) error
}

// RoleStatus is a role, the account that has it (nil when missing),
// whether that account has entries of the shop's own (InUse: the use
// cannot move), and whether it only has posted entries, which moving
// the use books again on the new account (Rebooks).
type RoleStatus struct {
	ledger.RoleInfo
	Account *ledger.Account
	InUse   bool
	Rebooks bool
}

// LedgerRolesUseCase lists the uses the books rely on and moves one to
// another account.
type LedgerRolesUseCase struct {
	db       *gorm.DB
	chart    RoleChart
	outbox   eventrecord.Enqueuer
	rebooker RoleRebooker
}

// WithRebooker lets a use move off an account that only has posted
// entries: those documents are booked again on the new account (posting
// reverses the old entries; nothing is edited). Without it such a use
// stays where it is.
func (uc *LedgerRolesUseCase) WithRebooker(r RoleRebooker) *LedgerRolesUseCase {
	uc.rebooker = r
	return uc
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
	booked, own, err := uc.lines(ctx, held)
	if err != nil {
		return nil, err
	}
	out := make([]RoleStatus, 0, len(ledger.AllRoles()))
	for _, r := range ledger.AllRoles() {
		s := RoleStatus{RoleInfo: r, Account: ledger.Holder(chart, r.Role)}
		if s.Account != nil {
			s.InUse, s.Rebooks = uc.locked(booked[s.Account.ID], own[s.Account.ID])
		}
		out = append(out, s)
	}
	return out, nil
}

// lines says which of ids have journal lines, and which have lines of
// the shop's own.
func (uc *LedgerRolesUseCase) lines(ctx context.Context, ids []string) (booked, own map[string]bool, err error) {
	if booked, err = uc.chart.AccountsWithLines(ctx, ids); err != nil {
		return nil, nil, err
	}
	if own, err = uc.chart.AccountsWithOwnLines(ctx, ids); err != nil {
		return nil, nil, err
	}
	return booked, own, nil
}

// locked: the use stays (entries of the shop's own, or posted ones with
// no way to book them again); rebooks: it moves, booking again.
func (uc *LedgerRolesUseCase) locked(booked, own bool) (locked, rebooks bool) {
	if own || (booked && uc.rebooker == nil) {
		return true, false
	}
	return false, booked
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
		locked, rebooks := false, false
		if holder != nil && holder.ID != id {
			booked, own, err := uc.lines(ctx, []string{holder.ID})
			if err != nil {
				return err
			}
			locked, rebooks = uc.locked(booked[holder.ID], own[holder.ID])
		}
		if err := ledger.CheckRolePick(chart, r, id, locked); err != nil {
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
			if rebooks {
				data["rebooked"] = true
			}
			if err := eventrecord.Record(ctx, uc.outbox, events.LedgerRoleAssigned, id, data); err != nil {
				return err
			}
			if rebooks {
				if err := uc.rebooker.ForgetAutoPostedOn(ctx, holder.ID); err != nil {
					return err
				}
				if err := eventrecord.Record(ctx, uc.outbox, events.PostingCatchUpRequested, tenant.IDFromContext(ctx), eventrecord.Data{"full": false}); err != nil {
					return err
				}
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
