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

// AccountStore is what editing the chart of accounts needs of storage,
// scoped to the tenant in ctx.
type AccountStore interface {
	List(ctx context.Context) ([]ledger.Account, error)
	Get(ctx context.Context, id string) (ledger.Account, error)
	CreateAll(ctx context.Context, accounts []ledger.Account) error
	Update(ctx context.Context, a ledger.Account) error
	// SetArchived archives the account at at, or restores it with nil.
	SetArchived(ctx context.Context, id string, at *time.Time) error
	Delete(ctx context.Context, id string) error
	// Usage says, per account of ids, what refers to it; unused accounts
	// are left out.
	Usage(ctx context.Context, ids []string) (map[string]ledger.Usage, error)
	// ReferencesForMerge is what refers to fromID, per kind of reference, and
	// whether a bank account is booked on intoID.
	ReferencesForMerge(ctx context.Context, fromID, intoID string) ([]ledger.MergeUse, bool, error)
	// Merge re-points what is not booked or issued from fromID to intoID
	// and deletes fromID; what moved.
	Merge(ctx context.Context, fromID, intoID string) ([]ledger.MergeUse, error)
}

// LedgerAccountsUseCase edits a shop's chart of accounts once it is set
// up: adds accounts, renames and renumbers them, changes the type of an
// account without entries, archives used accounts and deletes unused
// ones.
type LedgerAccountsUseCase struct {
	db       *gorm.DB
	accounts AccountStore
	outbox   eventrecord.Enqueuer
	now      func() time.Time
}

func NewLedgerAccountsUseCase(db *gorm.DB, accounts AccountStore, outbox eventrecord.Enqueuer) *LedgerAccountsUseCase {
	return &LedgerAccountsUseCase{db: db, accounts: accounts, outbox: outbox, now: func() time.Time { return time.Now().UTC() }}
}

// Usage is what refers to each of the shop's accounts; unused accounts
// are left out.
func (uc *LedgerAccountsUseCase) Usage(ctx context.Context) (map[string]ledger.Usage, error) {
	var out map[string]ledger.Usage
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		chart, err := uc.accounts.List(ctx)
		if err != nil {
			return err
		}
		ids := make([]string, len(chart))
		for i, a := range chart {
			ids[i] = a.ID
		}
		out, err = uc.accounts.Usage(ctx, ids)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("ledgerAccountUsage: %w", err)
	}
	return out, nil
}

// codeTaken says whether another account than id has code.
func codeTaken(chart []ledger.Account, code, id string) bool {
	for _, a := range chart {
		if a.Code == code && a.ID != id {
			return true
		}
	}
	return false
}

// Create adds an account of the shop's own at the end of the chart.
func (uc *LedgerAccountsUseCase) Create(ctx context.Context, d ledger.Draft) (ledger.Account, error) {
	var out ledger.Account
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		chart, err := uc.accounts.List(ctx)
		if err != nil {
			return err
		}
		if len(chart) == 0 {
			return ledger.ErrNotSetUp
		}
		a, err := ledger.NewAccount(tenant.IDFromContext(ctx), d, ledger.NextPosition(chart))
		if err != nil {
			return err
		}
		if codeTaken(chart, a.Code, "") {
			return ledger.ErrAccountCodeTaken
		}
		list := []ledger.Account{a}
		if err := uc.accounts.CreateAll(ctx, list); err != nil {
			return err
		}
		out = list[0]
		return eventrecord.Record(ctx, uc.outbox, events.LedgerAccountCreated, out.ID,
			eventrecord.Data{"code": out.Code, "type": string(out.Type)})
	})
	if err != nil {
		return ledger.Account{}, fmt.Errorf("createLedgerAccount: %w", err)
	}
	return out, nil
}

// Update changes an account's number, name or type; the type only while
// the account has no entries.
func (uc *LedgerAccountsUseCase) Update(ctx context.Context, id string, c ledger.Change) (ledger.Account, error) {
	var out ledger.Account
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		before, err := uc.accounts.Get(ctx, id)
		if err != nil {
			return err
		}
		booked := false
		if c.Type != nil && *c.Type != before.Type {
			u, err := uc.accounts.Usage(ctx, []string{id})
			if err != nil {
				return err
			}
			booked = u[id].Booked
		}
		after, err := before.Apply(c, booked)
		if err != nil {
			return err
		}
		var changed []string
		if after.Code != before.Code {
			changed = append(changed, "code")
		}
		if after.Name != before.Name {
			changed = append(changed, "name")
		}
		if after.Type != before.Type {
			changed = append(changed, "type")
		}
		out = after
		if len(changed) == 0 {
			return nil
		}
		if after.Code != before.Code {
			chart, err := uc.accounts.List(ctx)
			if err != nil {
				return err
			}
			if codeTaken(chart, after.Code, id) {
				return ledger.ErrAccountCodeTaken
			}
		}
		if err := uc.accounts.Update(ctx, after); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.LedgerAccountUpdated, id, eventrecord.Data{"fields": changed})
	})
	if err != nil {
		return ledger.Account{}, fmt.Errorf("updateLedgerAccount: %w", err)
	}
	return out, nil
}

// Archive takes an account out of use for new bookings; it stays in the
// reports and its history. Not an account the books rely on.
func (uc *LedgerAccountsUseCase) Archive(ctx context.Context, id string) (ledger.Account, error) {
	return uc.setArchived(ctx, id, true)
}

// Restore takes an account out of the archive.
func (uc *LedgerAccountsUseCase) Restore(ctx context.Context, id string) (ledger.Account, error) {
	return uc.setArchived(ctx, id, false)
}

func (uc *LedgerAccountsUseCase) setArchived(ctx context.Context, id string, archive bool) (ledger.Account, error) {
	var out ledger.Account
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		a, err := uc.accounts.Get(ctx, id)
		if err != nil {
			return err
		}
		out = a
		if a.Archived() == archive {
			return nil
		}
		action := events.LedgerAccountRestored
		var at *time.Time
		if archive {
			if err := a.CheckArchive(); err != nil {
				return err
			}
			now := uc.now()
			at, action = &now, events.LedgerAccountArchived
		}
		if err := uc.accounts.SetArchived(ctx, id, at); err != nil {
			return err
		}
		out.ArchivedAt = at
		return eventrecord.Record(ctx, uc.outbox, action, id)
	})
	if err != nil {
		return ledger.Account{}, fmt.Errorf("archiveLedgerAccount: %w", err)
	}
	return out, nil
}

// Delete removes an account nothing refers to; a used one can only be
// archived.
func (uc *LedgerAccountsUseCase) Delete(ctx context.Context, id string) error {
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		a, err := uc.accounts.Get(ctx, id)
		if err != nil {
			return err
		}
		u, err := uc.accounts.Usage(ctx, []string{id})
		if err != nil {
			return err
		}
		if err := a.CheckDelete(u[id]); err != nil {
			return err
		}
		if err := uc.accounts.Delete(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.LedgerAccountDeleted, id,
			eventrecord.Data{"code": a.Code, "type": string(a.Type)})
	})
	if err != nil {
		return fmt.Errorf("deleteLedgerAccount: %w", err)
	}
	return nil
}

// Duplicates lists the chart's accounts that look like one stored twice
// (ledger.SuspectedDuplicates); one nothing booked or issued names can be
// merged into the other (Merge).
func (uc *LedgerAccountsUseCase) Duplicates(ctx context.Context) ([]ledger.DuplicatePair, error) {
	var out []ledger.DuplicatePair
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		chart, err := uc.accounts.List(ctx)
		if err != nil {
			return err
		}
		out = ledger.SuspectedDuplicates(chart)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("ledgerAccountDuplicates: %w", err)
	}
	return out, nil
}
