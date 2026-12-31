package banking_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Reading payout reports automatically (#329).

const syncSecret = "0123456789abcdef0123456789abcdef"

type syncAccounts map[string]*banking.Summary

func (a syncAccounts) GetAccount(_ context.Context, id string) (*banking.Summary, error) {
	if s, ok := a[id]; ok {
		return s, nil
	}
	return nil, banking.ErrNotFound
}

type memSyncs struct{ byAccount map[string]banking.PayoutSync }

func (m *memSyncs) GetPayoutSync(_ context.Context, id string) (*banking.PayoutSync, error) {
	s, ok := m.byAccount[id]
	if !ok {
		return nil, banking.ErrPayoutSyncNotFound
	}
	return &s, nil
}
func (m *memSyncs) SavePayoutSync(_ context.Context, s *banking.PayoutSync) error {
	if s.ID == "" {
		s.ID = "sync-" + s.AccountID
	}
	m.byAccount[s.AccountID] = *s
	return nil
}
func (m *memSyncs) DeletePayoutSync(_ context.Context, id string) error {
	if _, ok := m.byAccount[id]; !ok {
		return banking.ErrPayoutSyncNotFound
	}
	delete(m.byAccount, id)
	return nil
}
func (m *memSyncs) ListPayoutSyncs(context.Context) ([]banking.PayoutSync, error) {
	var out []banking.PayoutSync
	for _, s := range m.byAccount {
		out = append(out, s)
	}
	return out, nil
}

type syncConns map[string]*integrations.Connection

func (c syncConns) FindByID(_ context.Context, id string) (*integrations.Connection, error) {
	if x, ok := c[id]; ok {
		return x, nil
	}
	return nil, integrations.ErrConnectionNotFound
}

// fakeSource is a provider making reports.
type fakeSource struct {
	gotKey  string
	until   time.Time
	started [][2]time.Time
	status  banking.PayoutReportStatus
	data    []byte
	err     error
}

func (f *fakeSource) NewPayoutReportSource(_ integrations.Provider, key string) (banking.PayoutReportSource, error) {
	f.gotKey = key
	return f, nil
}
func (f *fakeSource) AvailableUntil(context.Context) (time.Time, error) { return f.until, f.err }
func (f *fakeSource) Start(_ context.Context, from, to time.Time) (string, error) {
	f.started = append(f.started, [2]time.Time{from, to})
	return "frr_1", f.err
}
func (f *fakeSource) Report(context.Context, string) (banking.PayoutReport, error) {
	return banking.PayoutReport{Status: f.status, Data: f.data, Error: "boom"}, f.err
}

type fakeImporter struct {
	got []appbanking.Upload
	out *appbanking.PayoutImport
	err error
}

func (f *fakeImporter) ImportPayouts(_ context.Context, _ string, u appbanking.Upload) (*appbanking.PayoutImport, error) {
	f.got = append(f.got, u)
	return f.out, f.err
}

type syncSetup struct {
	syncs  *memSyncs
	src    *fakeSource
	imp    *fakeImporter
	outbox *eventrecordtest.Outbox
	now    time.Time
	svc    *appbanking.PayoutSyncs
}

func newSyncSetup(t *testing.T) *syncSetup {
	enc, err := crypto.Encrypt(syncSecret, "rk_live_reports")
	require.NoError(t, err)
	s := &syncSetup{syncs: &memSyncs{byAccount: map[string]banking.PayoutSync{}}, outbox: &eventrecordtest.Outbox{},
		src: &fakeSource{until: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), status: banking.PayoutReportSucceeded, data: []byte("csv")},
		imp: &fakeImporter{out: &appbanking.PayoutImport{Added: 2, Known: 1}}, now: time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)}
	accounts := syncAccounts{
		"fa-stripe":  {Account: banking.Account{ID: "fa-stripe", Kind: banking.KindPaymentProvider, Provider: banking.ProviderStripe}},
		"fa-revolut": {Account: banking.Account{ID: "fa-revolut", Kind: banking.KindPaymentProvider, Provider: banking.ProviderRevolut}},
		"fa-woo":     {Account: banking.Account{ID: "fa-woo", Kind: banking.KindPaymentProvider, Provider: banking.ProviderWoo}},
		"fa-bank":    {Account: banking.Account{ID: "fa-bank", Kind: banking.KindBank}},
	}
	conns := syncConns{"conn-stripe": {ID: "conn-stripe", Provider: integrations.ProviderStripe, ConsumerSecretEncrypted: enc},
		"conn-revolut": {ID: "conn-revolut", Provider: integrations.ProviderRevolut},
		"conn-gone":    {ID: "conn-gone", Provider: integrations.ProviderStripe, Status: integrations.StatusDisconnected}}
	s.svc = appbanking.NewPayoutSyncs(mockDB(t), accounts, s.syncs, conns, s.src, s.imp, syncSecret, s.outbox).
		WithClock(func() time.Time { return s.now })
	return s
}

func syncCtx() context.Context {
	return tenant.WithTenantID(context.Background(), "00000000-0000-4000-8000-0000000000aa")
}

var nov1 = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

func TestPayoutSyncs_Link(t *testing.T) {
	s := newSyncSetup(t)
	got, err := s.svc.Link(syncCtx(), "fa-stripe", "conn-stripe", nov1)
	require.NoError(t, err)
	assert.Equal(t, nov1, got.SyncFrom)
	ev, err := s.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, events.BankPayoutSyncLinked.Subject, ev.Subject)
	assert.NotContains(t, ev.Payload, "rk_live_reports")

	_, err = s.svc.Link(syncCtx(), "fa-stripe", "conn-stripe", nov1.AddDate(0, 0, 5))
	require.NoError(t, err)
	assert.Equal(t, events.BankPayoutSyncUpdated.Subject, s.outbox.Events[1].Subject)
	assert.Equal(t, [2]any{"2026-11-01", "2026-11-06"}, s.outbox.Events[1].Changes()["sync_from"])
}

// #412: a Revolut Merchant account reads its payouts with the shop's
// Revolut connection.
func TestPayoutSyncs_Link_revolut(t *testing.T) {
	got, err := newSyncSetup(t).svc.Link(syncCtx(), "fa-revolut", "conn-revolut", nov1)
	require.NoError(t, err)
	assert.Equal(t, "conn-revolut", got.ConnectionID)
}

func TestPayoutSyncs_Link_refuses(t *testing.T) {
	cases := map[string]struct {
		account, conn string
		from          time.Time
		want          error
	}{
		"not a provider":         {"fa-bank", "conn-stripe", nov1, banking.ErrPayoutSyncNotProvider},
		"another provider":       {"fa-stripe", "conn-revolut", nov1, banking.ErrPayoutSyncProvider},
		"not read automatically": {"fa-woo", "conn-revolut", nov1, banking.ErrPayoutSyncProvider},
		"in the future":          {"fa-stripe", "conn-stripe", nov1.AddDate(1, 0, 0), banking.ErrPayoutSyncFrom},
		"unknown connection":     {"fa-stripe", "conn-none", nov1, integrations.ErrConnectionNotFound},
		"disconnected":           {"fa-stripe", "conn-gone", nov1, banking.ErrPayoutSyncProvider},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := newSyncSetup(t).svc.Link(syncCtx(), tc.account, tc.conn, tc.from)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

// The job asks for a report, reads it once made, and is then up to date
// until the provider has new data.
func TestPayoutSyncs_Run(t *testing.T) {
	s := newSyncSetup(t)
	_, err := s.svc.Link(syncCtx(), "fa-stripe", "conn-stripe", nov1)
	require.NoError(t, err)

	require.NoError(t, s.svc.Run(context.Background()))
	require.Len(t, s.src.started, 1)
	assert.Equal(t, [2]time.Time{nov1, s.src.until}, s.src.started[0])
	assert.Equal(t, "rk_live_reports", s.src.gotKey, "the connection's key, decrypted")
	assert.Equal(t, "frr_1", s.syncs.byAccount["fa-stripe"].PendingRunID)
	assert.Empty(t, s.imp.got)

	s.now = s.now.Add(15 * time.Minute)
	require.NoError(t, s.svc.Run(context.Background()))
	require.Len(t, s.imp.got, 1, "read as an uploaded report")
	assert.Equal(t, []byte("csv"), s.imp.got[0].Data)
	got := s.syncs.byAccount["fa-stripe"]
	assert.Empty(t, got.PendingRunID)
	assert.Equal(t, s.src.until, *got.SyncedTo)
	assert.Equal(t, s.now, *got.LastSyncedAt)
	last := s.outbox.Events[len(s.outbox.Events)-1]
	assert.Equal(t, events.BankPayoutSyncSynced.Subject, last.Subject)
	assert.Equal(t, true, last.Data()["ok"])
	assert.Equal(t, float64(2), last.Data()["added"])

	s.now = s.now.Add(15 * time.Minute)
	require.NoError(t, s.svc.Run(context.Background()))
	assert.Len(t, s.src.started, 1, "not due again until tomorrow")

	s.now = s.now.Add(24 * time.Hour)
	require.NoError(t, s.svc.Run(context.Background()))
	assert.Len(t, s.src.started, 1, "no new data: up to date")
	assert.Empty(t, s.syncs.byAccount["fa-stripe"].LastErrorCode)
}

func TestPayoutSyncs_failuresAreRecorded(t *testing.T) {
	cases := map[string]struct {
		edit func(*syncSetup)
		code string
	}{
		"key refused":   {func(s *syncSetup) { s.src.err = banking.ErrPayoutSyncKeyRejected }, "PAYOUT_SYNC_KEY_REJECTED"},
		"no permission": {func(s *syncSetup) { s.src.err = banking.ErrPayoutSyncPermission }, "PAYOUT_SYNC_PERMISSION"},
		"network":       {func(s *syncSetup) { s.src.err = errors.New("dial tcp: timeout") }, "PAYOUT_SYNC_FAILED"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := newSyncSetup(t)
			_, err := s.svc.Link(syncCtx(), "fa-stripe", "conn-stripe", nov1)
			require.NoError(t, err)
			tc.edit(s)
			require.NoError(t, s.svc.Run(context.Background()), "one failing does not stop the job")
			got := s.syncs.byAccount["fa-stripe"]
			assert.Equal(t, tc.code, got.LastErrorCode)
			assert.Equal(t, 1, got.Failures)
			last := s.outbox.Events[len(s.outbox.Events)-1]
			assert.Equal(t, false, last.Data()["ok"])
			assert.Equal(t, tc.code, last.Data()["error_code"])
		})
	}
}

func TestPayoutSyncs_aFailedReportOrImportIsRecorded(t *testing.T) {
	s := newSyncSetup(t)
	_, err := s.svc.Link(syncCtx(), "fa-stripe", "conn-stripe", nov1)
	require.NoError(t, err)
	_, err = s.svc.SyncNow(syncCtx(), "fa-stripe")
	require.NoError(t, err)
	s.src.status = banking.PayoutReportFailed
	got, err := s.svc.SyncNow(syncCtx(), "fa-stripe")
	require.NoError(t, err)
	assert.Equal(t, "PAYOUT_SYNC_REPORT_FAILED", got.LastErrorCode)
	assert.Empty(t, got.PendingRunID, "asked for again")

	s.now = s.now.Add(2 * time.Hour)
	s.src.status = banking.PayoutReportSucceeded
	_, err = s.svc.SyncNow(syncCtx(), "fa-stripe")
	require.NoError(t, err)
	s.imp.err = banking.ErrPayoutsEmpty
	got, err = s.svc.SyncNow(syncCtx(), "fa-stripe")
	require.NoError(t, err)
	assert.Empty(t, got.LastErrorCode, "a period without payouts is read too")
	require.NotNil(t, got.SyncedTo)

	s.now = s.now.Add(25 * time.Hour)
	s.src.until = s.src.until.Add(24 * time.Hour)
	_, err = s.svc.SyncNow(syncCtx(), "fa-stripe")
	require.NoError(t, err)
	s.imp.err = banking.ErrCurrencyMismatch
	got, err = s.svc.SyncNow(syncCtx(), "fa-stripe")
	require.NoError(t, err)
	assert.Empty(t, got.LastErrorCode, "only payouts in another currency: nothing to add, not a failure")
}

func TestPayoutSyncs_aDisconnectedConnectionIsTold(t *testing.T) {
	s := newSyncSetup(t)
	_, err := s.svc.Link(syncCtx(), "fa-stripe", "conn-stripe", nov1)
	require.NoError(t, err)
	got := s.syncs.byAccount["fa-stripe"]
	got.ConnectionID = "conn-gone" // the shop disconnected Stripe since
	s.syncs.byAccount["fa-stripe"] = got
	out, err := s.svc.SyncNow(syncCtx(), "fa-stripe")
	require.NoError(t, err)
	assert.Equal(t, "PAYOUT_SYNC_KEY_REJECTED", out.LastErrorCode)
	assert.Empty(t, s.src.started)
}

func TestPayoutSyncs_Unlink(t *testing.T) {
	s := newSyncSetup(t)
	_, err := s.svc.Link(syncCtx(), "fa-stripe", "conn-stripe", nov1)
	require.NoError(t, err)
	require.NoError(t, s.svc.Unlink(syncCtx(), "fa-stripe"))
	assert.Equal(t, events.BankPayoutSyncUnlinked.Subject, s.outbox.Events[1].Subject)
	_, err = s.svc.Get(syncCtx(), "fa-stripe")
	assert.ErrorIs(t, err, banking.ErrPayoutSyncNotFound)
	assert.ErrorIs(t, s.svc.Unlink(syncCtx(), "fa-stripe"), banking.ErrPayoutSyncNotFound)
}
