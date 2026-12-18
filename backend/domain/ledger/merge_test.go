package ledger

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func mergeChart() []Account {
	return []Account{
		{ID: "keep", Code: "4500", Name: "Office costs", Type: Expenses},
		{ID: "dup", Code: "4510", Name: "office-costs", Type: Expenses},
		{ID: "other", Code: "4600", Name: "Travel", Type: Expenses},
	}
}

func TestCheckMerge(t *testing.T) {
	chart := mergeChart()
	keep, dup, other := chart[0], chart[1], chart[2]
	archived := keep
	at := time.Now()
	archived.ArchivedAt = &at
	withRole := dup
	withRole.Role = RoleBank

	assert.NoError(t, CheckMerge(dup, keep, chart))
	assert.NoError(t, CheckMerge(keep, dup, chart), "either one of a pair can be kept")
	assert.ErrorIs(t, CheckMerge(dup, dup, chart), ErrMergeSameAccount)
	assert.ErrorIs(t, CheckMerge(other, keep, chart), ErrMergeNotDuplicate, "only a listed pair")
	assert.ErrorIs(t, CheckMerge(dup, archived, []Account{archived, dup}), ErrMergeIntoArchived)
	assert.ErrorIs(t, CheckMerge(withRole, keep, []Account{keep, withRole}), ErrAccountHasRole)
}

func TestMergePlan(t *testing.T) {
	free := MergePlan{Uses: []MergeUse{{Ref: "bank_rules", Moves: 2}, {Ref: "vat_codes", Moves: 1}}}
	assert.NoError(t, free.Check())
	assert.Equal(t, 3, free.Moved())

	booked := MergePlan{Uses: []MergeUse{{Ref: "bank_rules", Moves: 2}, {Ref: "journal_lines", Blocks: 4}}}
	assert.ErrorIs(t, booked.Check(), ErrMergeAccountUsed)

	issued := MergePlan{Uses: []MergeUse{{Ref: "invoice_lines", Moves: 1, Blocks: 1}}}
	assert.ErrorIs(t, issued.Check(), ErrMergeAccountUsed, "a draft moves, an issued invoice blocks")

	banks := MergePlan{Uses: []MergeUse{{Ref: RefBankAccounts, Moves: 1}}, IntoBankLinked: true}
	assert.ErrorIs(t, banks.Check(), ErrMergeBothBankAccounts)
	assert.NoError(t, MergePlan{IntoBankLinked: true}.Check(), "only when the duplicate has a bank account too")
}
