package periods_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	periodsapp "github.com/adirkuhn/commerceos/application/periods"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// distribution is a periodsapp.Distribution answering lines or err.
type distribution struct {
	lines  []journal.Line
	err    error
	asked  periods.Year
	result int64
}

func (d *distribution) ClosingLines(_ context.Context, y periods.Year, resultAccountID string, resultMinor int64) ([]journal.Line, error) {
	d.asked, d.result = y, resultMinor
	return d.lines, d.err
}

func setUpSplit(t *testing.T, dist *distribution) (*periodsapp.Service, *store) {
	st := &store{first: dp("2025-03-01")}
	now := d("2026-05-10").Add(10 * time.Hour)
	svc := periodsapp.NewService(periodsapp.Deps{DB: mockDB(t), Store: st, Books: st, Poster: st, Entries: st, Chart: accounts,
		Outbox: &eventrecordtest.Outbox{}, Now: func() time.Time { return now }, Distribution: dist})
	st.pl = []periods.AccountBalance{{AccountID: "rev", BalanceMinor: -50000}, {AccountID: "exp", BalanceMinor: 20000}}
	return svc, st
}

func TestClose_books_the_result_distribution_in_the_closing_entry(t *testing.T) {
	split := []journal.Line{{AccountID: "res", AmountMinor: 30000}, {AccountID: "cap-a", AmountMinor: -30000}}
	dist := &distribution{lines: split}
	svc, st := setUpSplit(t, dist)
	ov, err := svc.Overview(ctxAs(tenant.RoleCustomerAdmin))
	require.NoError(t, err)

	p, err := svc.ClosingPreview(ctxAs(tenant.RoleCustomerAdmin), ov.Years[0].ID)
	require.NoError(t, err)
	assert.NoError(t, p.Blocked)
	assert.Equal(t, split, p.Distribution)
	assert.Equal(t, int64(30000), dist.result)
	assert.Equal(t, ov.Years[0].ID, dist.asked.ID)

	_, err = svc.Close(ctxAs(tenant.RoleCustomerAdmin), ov.Years[0].ID)
	require.NoError(t, err)
	require.Len(t, st.entries, 1)
	lines := st.entries[0].Lines
	require.Len(t, lines, 5)
	// The split follows the P&L lines in the same entry.
	assert.Equal(t, "res", lines[3].AccountID)
	assert.Equal(t, int64(30000), lines[3].AmountMinor)
	assert.Equal(t, "cap-a", lines[4].AccountID)
	assert.Equal(t, int64(-30000), lines[4].AmountMinor)
}

var errSplitMissing = errs.New("TEST_SPLIT_MISSING", "set the split")

func TestClose_refused_while_the_distribution_cannot_be_booked(t *testing.T) {
	svc, st := setUpSplit(t, &distribution{err: errSplitMissing})
	ov, err := svc.Overview(ctxAs(tenant.RoleCustomerAdmin))
	require.NoError(t, err)

	p, err := svc.ClosingPreview(ctxAs(tenant.RoleCustomerAdmin), ov.Years[0].ID)
	require.NoError(t, err)
	assert.ErrorIs(t, p.Blocked, errSplitMissing)

	_, err = svc.Close(ctxAs(tenant.RoleCustomerAdmin), ov.Years[0].ID)
	assert.ErrorIs(t, err, errSplitMissing)
	assert.Empty(t, st.entries)
}

func TestClosingPreview_fails_when_the_distribution_does(t *testing.T) {
	svc, _ := setUpSplit(t, &distribution{err: errors.New("db down")})
	ov, err := svc.Overview(ctxAs(tenant.RoleCustomerAdmin))
	require.NoError(t, err)
	_, err = svc.ClosingPreview(ctxAs(tenant.RoleCustomerAdmin), ov.Years[0].ID)
	assert.ErrorContains(t, err, "db down")
}
