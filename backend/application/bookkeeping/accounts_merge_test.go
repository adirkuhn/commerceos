package bookkeeping_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

func (s *accountStore) ReferencesForMerge(context.Context, string, string) ([]ledger.MergeUse, bool, error) {
	return s.mergeUses, s.intoBank, nil
}

func (s *accountStore) Merge(_ context.Context, from, into string) ([]ledger.MergeUse, error) {
	s.merged = append(s.merged, [2]string{from, into})
	return s.mergeUses, nil
}

// mergeStore is a chart with "office" listed twice: "office2" is the
// duplicate.
func mergeStore() *accountStore {
	s := newAccountStore()
	s.accounts = append(s.accounts, ledger.Account{ID: "office2", Code: "4110", Name: "office", Type: ledger.Expenses, Position: 3})
	s.mergeUses = []ledger.MergeUse{{Ref: "bank_rules", Moves: 2}, {Ref: "supplier_defaults", Moves: 1}}
	return s
}

func TestMergeLedgerAccountPreview_saysWhatMoves(t *testing.T) {
	s, out := mergeStore(), &eventrecordtest.Outbox{}
	plan, err := accountsUC(t, s, out).MergePreview(shopCtx(), "office2", "office")
	require.NoError(t, err)
	assert.Equal(t, "office2", plan.From.ID)
	assert.Equal(t, "office", plan.Into.ID)
	assert.Equal(t, s.mergeUses, plan.Uses)
	assert.Empty(t, out.Events, "a preview changes nothing")
	assert.Empty(t, s.merged)
}

func TestMergeLedgerAccount_movesAndRecordsOneEvent(t *testing.T) {
	s, out := mergeStore(), &eventrecordtest.Outbox{}
	got, err := accountsUC(t, s, out).Merge(shopCtx(), "office2", "office")
	require.NoError(t, err)
	assert.Equal(t, "office", got.Into.ID)
	assert.Equal(t, [][2]string{{"office2", "office"}}, s.merged)
	ev, err := out.Only()
	require.NoError(t, err)
	assert.Equal(t, "bookkeeping.ledger_account.merged", ev.Subject)
	assert.Equal(t, map[string][2]any{
		"bank_rules":        {"office2", "office"},
		"supplier_defaults": {"office2", "office"},
	}, ev.Changes())
	data := ev.Data()
	assert.Equal(t, "office2", data["merged_id"])
	assert.Equal(t, "4110", data["merged_code"])
	assert.Equal(t, map[string]any{"bank_rules": float64(2), "supplier_defaults": float64(1)}, data["moved"])
}

func TestMergeLedgerAccount_refusals(t *testing.T) {
	cases := map[string]struct {
		from, into string
		setup      func(*accountStore)
		want       error
	}{
		"booked or issued": {from: "office2", into: "office", want: ledger.ErrMergeAccountUsed,
			setup: func(s *accountStore) {
				s.mergeUses = append(s.mergeUses, ledger.MergeUse{Ref: "journal_lines", Blocks: 3})
			}},
		"two bank accounts": {from: "office2", into: "office", want: ledger.ErrMergeBothBankAccounts,
			setup: func(s *accountStore) {
				s.mergeUses = []ledger.MergeUse{{Ref: ledger.RefBankAccounts, Moves: 1}}
				s.intoBank = true
			}},
		"not listed as one twice": {from: "rent", into: "office", want: ledger.ErrMergeNotDuplicate},
		"itself":                  {from: "office", into: "office", want: ledger.ErrMergeSameAccount},
		"unknown":                 {from: "nope", into: "office", want: ledger.ErrAccountNotFound},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s, out := mergeStore(), &eventrecordtest.Outbox{}
			if c.setup != nil {
				c.setup(s)
			}
			_, err := accountsUC(t, s, out).Merge(shopCtx(), c.from, c.into)
			assert.ErrorIs(t, err, c.want)
			assert.Empty(t, s.merged)
			assert.Empty(t, out.Events)
		})
	}
}
