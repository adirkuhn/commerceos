package bookkeeping_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

// reviewStore is a chart's setup, its reset state and what was done.
type reviewStore struct {
	setup     *ledger.Setup
	state     ledger.ResetState
	confirmed *time.Time
	reset     bool
	linked    bool
}

func (s *reviewStore) Get(context.Context) (*ledger.Setup, error) { return s.setup, nil }
func (s *reviewStore) Save(_ context.Context, x ledger.Setup) error {
	s.setup = &x
	return nil
}
func (s *reviewStore) Confirm(_ context.Context, at time.Time) error {
	if s.setup == nil {
		return ledger.ErrNotSetUp
	}
	if !s.setup.Held {
		return ledger.ErrChartConfirmed
	}
	s.setup.Held = false
	s.confirmed = &at
	return nil
}
func (s *reviewStore) ChartState(context.Context) (ledger.ResetState, error) { return s.state, nil }
func (s *reviewStore) Reset(context.Context) (appbookkeeping.ResetCounts, error) {
	s.reset = true
	s.setup = nil
	return appbookkeeping.ResetCounts{Accounts: 12, Entries: 3}, nil
}
func (s *reviewStore) LinkUnlinked(context.Context) error {
	s.linked = true
	return nil
}

func TestConfirmChart_starts_bookkeeping_and_links_bank_accounts(t *testing.T) {
	store := &reviewStore{setup: &ledger.Setup{Held: true}}
	out := &eventrecordtest.Outbox{}
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	uc := appbookkeeping.NewConfirmChartUseCase(newMockGormDB(t), store, store, out, func() time.Time { return at })

	require.NoError(t, uc.Execute(shopCtx()))

	assert.Equal(t, &at, store.confirmed)
	assert.True(t, store.linked, "bank accounts made before the chart get their ledger account")
	assert.Equal(t, []string{events.ChartConfirmed.Subject}, out.Subjects())
}

func TestConfirmChart_twice_is_refused(t *testing.T) {
	store := &reviewStore{setup: &ledger.Setup{}}
	uc := appbookkeeping.NewConfirmChartUseCase(newMockGormDB(t), store, store, &eventrecordtest.Outbox{}, time.Now)
	assert.ErrorIs(t, uc.Execute(shopCtx()), ledger.ErrChartConfirmed)
}

func TestResetChart_removes_a_chart_with_only_posted_entries(t *testing.T) {
	store := &reviewStore{setup: &ledger.Setup{}}
	out := &eventrecordtest.Outbox{}
	uc := appbookkeeping.NewResetChartUseCase(newMockGormDB(t), store, store, out)

	require.NoError(t, uc.Execute(shopCtx()))

	assert.True(t, store.reset)
	ev, err := out.Only()
	require.NoError(t, err)
	assert.Equal(t, events.ChartReset.Subject, ev.Subject)
	assert.EqualValues(t, 12, ev.Payload["data"].(map[string]any)["accounts"])
	assert.EqualValues(t, 3, ev.Payload["data"].(map[string]any)["entries"])
}

func TestResetChart_refuses_when_blocked_and_says_why(t *testing.T) {
	store := &reviewStore{setup: &ledger.Setup{}, state: ledger.ResetState{OwnEntries: true, InUse: []string{"bank_rules"}}}
	out := &eventrecordtest.Outbox{}
	err := appbookkeeping.NewResetChartUseCase(newMockGormDB(t), store, store, out).Execute(shopCtx())

	assert.ErrorIs(t, err, ledger.ErrResetBlocked)
	assert.Contains(t, err.Error(), "own_entries, accounts_in_use")
	assert.False(t, store.reset)
	assert.Empty(t, out.Events)
}

func TestResetChart_without_a_chart(t *testing.T) {
	store := &reviewStore{}
	err := appbookkeeping.NewResetChartUseCase(newMockGormDB(t), store, store, &eventrecordtest.Outbox{}).Execute(shopCtx())
	assert.ErrorIs(t, err, ledger.ErrNotSetUp)
}

func TestSetUpChart_holds_posting_until_started(t *testing.T) {
	setups := &stubSetups{}
	uc := appbookkeeping.NewSetUpChartUseCase(newMockGormDB(t), &stubLedger{}, setups, dutchShop(), &eventrecordtest.Outbox{})
	_, err := uc.Execute(shopCtx(), "", nil)
	require.NoError(t, err)
	assert.True(t, setups.setup.Held)
}

func TestGetChart_tells_what_blocks_a_reset(t *testing.T) {
	store := &reviewStore{setup: &ledger.Setup{Held: true}, state: ledger.ResetState{VATFiled: true}}
	uc := appbookkeeping.NewGetChartUseCase(newMockGormDB(t), store, dutchShop(), noProfile()).WithReset(store)
	got, err := uc.Execute(shopCtx())
	require.NoError(t, err)
	assert.True(t, got.Setup.Held)
	assert.Equal(t, []ledger.ResetBlocker{ledger.BlockVATFiled}, got.ResetBlockers)
}
