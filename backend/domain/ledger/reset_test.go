package ledger_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/ledger"
)

func TestResetState_blockers_name_every_reason_in_order(t *testing.T) {
	s := ledger.ResetState{Imported: true, OwnEntries: true, VATFiled: true, YearClosed: true, InUse: []string{"invoice_lines"}}
	assert.Equal(t, []ledger.ResetBlocker{ledger.BlockImported, ledger.BlockOwnEntries, ledger.BlockVATFiled, ledger.BlockYearClosed, ledger.BlockAccountsInUse}, s.Blockers())
}

func TestResetState_with_only_posted_entries_has_no_blockers(t *testing.T) {
	assert.Empty(t, ledger.ResetState{}.Blockers())
	assert.NoError(t, ledger.ResetState{}.Check())
}

func TestResetState_Check_refuses_when_blocked(t *testing.T) {
	err := ledger.ResetState{VATFiled: true}.Check()
	assert.True(t, errors.Is(err, ledger.ErrResetBlocked))
	assert.Contains(t, err.Error(), "vat_filed")
}

func TestSetup_Held_is_off_unless_said(t *testing.T) {
	assert.False(t, ledger.Setup{}.Held)
}
