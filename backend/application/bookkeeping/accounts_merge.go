package bookkeeping

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// plan reads both accounts and what refers to fromID, after checking the
// two are a listed pair that may merge (ledger.CheckMerge).
func (uc *LedgerAccountsUseCase) plan(ctx context.Context, fromID, intoID string) (ledger.MergePlan, error) {
	from, err := uc.accounts.Get(ctx, fromID)
	if err != nil {
		return ledger.MergePlan{}, err
	}
	into, err := uc.accounts.Get(ctx, intoID)
	if err != nil {
		return ledger.MergePlan{}, err
	}
	chart, err := uc.accounts.List(ctx)
	if err != nil {
		return ledger.MergePlan{}, err
	}
	if err := ledger.CheckMerge(from, into, chart); err != nil {
		return ledger.MergePlan{}, err
	}
	uses, intoBank, err := uc.accounts.ReferencesForMerge(ctx, fromID, intoID)
	if err != nil {
		return ledger.MergePlan{}, err
	}
	return ledger.MergePlan{From: from, Into: into, Uses: uses, IntoBankLinked: intoBank}, nil
}

// MergePreview is what merging fromID into intoID would move, and what
// (bookings, payments, issued documents) refuses it: plan.Check.
func (uc *LedgerAccountsUseCase) MergePreview(ctx context.Context, fromID, intoID string) (ledger.MergePlan, error) {
	var out ledger.MergePlan
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.plan(ctx, fromID, intoID)
		return err
	})
	if err != nil {
		return ledger.MergePlan{}, fmt.Errorf("ledgerAccountMergePreview: %w", err)
	}
	return out, nil
}

// Merge folds fromID, an account listed as one account twice with
// intoID, into intoID: only while nothing booked or issued names it. In
// one transaction every rule, default, mapping, VAT code, bank account
// link, draft document and template naming fromID names intoID instead,
// and fromID is deleted. Nothing booked moves, so locked periods stay as
// they are. One event on intoID lists what moved, before and after.
func (uc *LedgerAccountsUseCase) Merge(ctx context.Context, fromID, intoID string) (ledger.MergePlan, error) {
	var out ledger.MergePlan
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		plan, err := uc.plan(ctx, fromID, intoID)
		if err != nil {
			return err
		}
		if err := plan.Check(); err != nil {
			return err
		}
		moved, err := uc.accounts.Merge(ctx, fromID, intoID)
		if err != nil {
			return err
		}
		plan.Uses = moved
		out = plan
		changes := eventrecord.NewChanges()
		counts := map[string]int{}
		for _, u := range moved {
			changes.Set(u.Ref, fromID, intoID)
			counts[u.Ref] = u.Moves
		}
		return eventrecord.Record(ctx, uc.outbox, events.LedgerAccountMerged, intoID, changes,
			eventrecord.Data{"merged_id": fromID, "merged_code": plan.From.Code, "merged_name": plan.From.Name, "moved": counts})
	})
	if err != nil {
		return ledger.MergePlan{}, fmt.Errorf("mergeLedgerAccount: %w", err)
	}
	return out, nil
}
