package banking

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Reading payout reports automatically (#329): a provider account linked
// to the shop's connection to its provider fetches its payout reports and
// reads each as an uploaded report is (ImportPayouts): known payouts are
// never added twice, and one in a filed VAT period is kept, not booked.

// PayoutConnections finds the shop's connection to a provider.
type PayoutConnections interface {
	FindByID(ctx context.Context, id string) (*integrations.Connection, error)
}

// PayoutSources makes a report source for a provider's key.
type PayoutSources interface {
	NewPayoutReportSource(provider integrations.Provider, apiKey string) (banking.PayoutReportSource, error)
}

type payoutAccounts interface {
	GetAccount(ctx context.Context, id string) (*banking.Summary, error)
}

type payoutImporter interface {
	ImportPayouts(ctx context.Context, accountID string, file Upload) (*PayoutImport, error)
}

// syncProviders: the account providers whose reports are read, and the
// connection each needs.
var syncProviders = map[banking.Provider]integrations.Provider{
	banking.ProviderStripe:  integrations.ProviderStripe,
	banking.ProviderRevolut: integrations.ProviderRevolut,
}

// PayoutSyncs links provider accounts to connections and reads their
// reports.
type PayoutSyncs struct {
	db       *gorm.DB
	accounts payoutAccounts
	syncs    banking.PayoutSyncRepository
	conns    PayoutConnections
	sources  PayoutSources
	importer payoutImporter
	secret   string
	outbox   eventrecord.Enqueuer
	now      func() time.Time
}

func NewPayoutSyncs(db *gorm.DB, accounts payoutAccounts, syncs banking.PayoutSyncRepository, conns PayoutConnections,
	sources PayoutSources, importer payoutImporter, encryptionSecret string, outbox eventrecord.Enqueuer) *PayoutSyncs {
	return &PayoutSyncs{db: db, accounts: accounts, syncs: syncs, conns: conns, sources: sources, importer: importer,
		secret: encryptionSecret, outbox: outbox, now: time.Now}
}

// WithClock sets "now", for tests.
func (p *PayoutSyncs) WithClock(now func() time.Time) *PayoutSyncs {
	p.now = now
	return p
}

// Get is the account's sync; ErrPayoutSyncNotFound when it has none.
func (p *PayoutSyncs) Get(ctx context.Context, accountID string) (*banking.PayoutSync, error) {
	var out *banking.PayoutSync
	err := tenant.WithTenant(ctx, p.db, func(ctx context.Context) error {
		var err error
		out, err = p.syncs.GetPayoutSync(ctx, accountID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getPayoutSync: %w", err)
	}
	return out, nil
}

// Link reads the account's payout reports through the connection from
// syncFrom on; linked again, it reads from the new day.
func (p *PayoutSyncs) Link(ctx context.Context, accountID, connectionID string, syncFrom time.Time) (*banking.PayoutSync, error) {
	syncFrom = time.Date(syncFrom.Year(), syncFrom.Month(), syncFrom.Day(), 0, 0, 0, 0, time.UTC)
	if syncFrom.IsZero() || syncFrom.After(p.now().UTC()) {
		return nil, fmt.Errorf("linkPayoutSync: %w", banking.ErrPayoutSyncFrom)
	}
	var out banking.PayoutSync
	err := tenant.WithTenant(ctx, p.db, func(ctx context.Context) error {
		a, err := p.accounts.GetAccount(ctx, accountID)
		if err != nil {
			return err
		}
		if a.Kind != banking.KindPaymentProvider {
			return banking.ErrPayoutSyncNotProvider
		}
		conn, err := p.conns.FindByID(ctx, connectionID)
		if err != nil {
			return err
		}
		if want, ok := syncProviders[a.Provider]; !ok || conn.Provider != want || conn.Status == integrations.StatusDisconnected {
			return banking.ErrPayoutSyncProvider
		}
		before, err := p.syncs.GetPayoutSync(ctx, accountID)
		action := events.BankPayoutSyncUpdated
		switch {
		case errors.Is(err, banking.ErrPayoutSyncNotFound):
			before, action = nil, events.BankPayoutSyncLinked
		case err != nil:
			return err
		}
		out = banking.PayoutSync{TenantID: tenant.IDFromContext(ctx), AccountID: accountID, ConnectionID: connectionID, SyncFrom: syncFrom}
		changes := eventrecord.NewChanges()
		if before != nil {
			out.ID, out.CreatedAt = before.ID, before.CreatedAt
			changes.Set("connection_id", before.ConnectionID, connectionID).Set("sync_from", before.SyncFrom.Format(time.DateOnly), syncFrom.Format(time.DateOnly))
		}
		if err := p.syncs.SavePayoutSync(ctx, &out); err != nil {
			return err
		}
		return eventrecord.Record(ctx, p.outbox, action, out.ID,
			eventrecord.Data{"account_id": accountID, "connection_id": connectionID, "sync_from": syncFrom.Format(time.DateOnly)}, changes)
	})
	if err != nil {
		return nil, fmt.Errorf("linkPayoutSync: %w", err)
	}
	return &out, nil
}

// Unlink stops reading the account's reports; what was read stays.
func (p *PayoutSyncs) Unlink(ctx context.Context, accountID string) error {
	err := tenant.WithTenant(ctx, p.db, func(ctx context.Context) error {
		s, err := p.syncs.GetPayoutSync(ctx, accountID)
		if err != nil {
			return err
		}
		if err := p.syncs.DeletePayoutSync(ctx, accountID); err != nil {
			return err
		}
		return eventrecord.Record(ctx, p.outbox, events.BankPayoutSyncUnlinked, s.ID, eventrecord.Data{"account_id": accountID})
	})
	if err != nil {
		return fmt.Errorf("unlinkPayoutSync: %w", err)
	}
	return nil
}

// SyncNow takes the account's next step at once: asks for a report, or
// reads the one being made.
func (p *PayoutSyncs) SyncNow(ctx context.Context, accountID string) (*banking.PayoutSync, error) {
	s, err := p.Get(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if err := p.step(ctx, s); err != nil {
		return nil, fmt.Errorf("syncPayoutsNow: %w", err)
	}
	return s, nil
}

// Run is the scheduled job: every shop's due syncs, one step each. One
// failing does not stop the rest.
func (p *PayoutSyncs) Run(ctx context.Context) error {
	var all []banking.PayoutSync
	if err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), p.db, func(ctx context.Context) error {
		var err error
		all, err = p.syncs.ListPayoutSyncs(ctx)
		return err
	}); err != nil {
		return fmt.Errorf("payoutReportSync: %w", err)
	}
	now := p.now().UTC()
	for i := range all {
		s := &all[i]
		if !s.Due(now) {
			continue
		}
		if err := p.step(tenant.AsTenant(ctx, s.TenantID), s); err != nil {
			log.Printf("payout report sync: account %s: %v", s.AccountID, err)
		}
	}
	return nil
}

// step asks for the next report, or reads the pending one, and records
// how it went. A provider's refusal or a report that cannot be read is
// recorded on the sync (and returns nil); only a failure to record it
// returns an error.
func (p *PayoutSyncs) step(ctx context.Context, s *banking.PayoutSync) error {
	now := p.now().UTC()
	added, known, err := p.advance(ctx, s, now)
	if err != nil {
		s.Failed(now, payoutSyncCode(err))
		log.Printf("payout report sync: account %s: %v", s.AccountID, err)
	}
	return tenant.WithTenant(ctx, p.db, func(ctx context.Context) error {
		if err := p.syncs.SavePayoutSync(ctx, s); err != nil {
			return err
		}
		if s.PendingRunID != "" && err == nil {
			return nil // asked for, or still being made: nothing read yet
		}
		return eventrecord.Record(ctx, p.outbox, events.BankPayoutSyncSynced, s.ID, eventrecord.Data{"account_id": s.AccountID,
			"ok": err == nil, "added": added, "known": known, "error_code": s.LastErrorCode})
	})
}

func (p *PayoutSyncs) advance(ctx context.Context, s *banking.PayoutSync, now time.Time) (added, known int, err error) {
	src, err := p.source(ctx, s.ConnectionID)
	if err != nil {
		return 0, 0, err
	}
	if s.PendingRunID != "" {
		r, err := src.Report(ctx, s.PendingRunID)
		if err != nil {
			return 0, 0, err
		}
		switch r.Status {
		case banking.PayoutReportPending:
			return 0, 0, nil
		case banking.PayoutReportFailed:
			return 0, 0, fmt.Errorf("%w: %s", banking.ErrPayoutSyncReport, r.Error)
		}
		imp, err := p.importer.ImportPayouts(ctx, s.AccountID, Upload{Name: "payouts-" + s.PendingRunID + ".csv", Data: r.Data})
		switch {
		// No payouts, or only ones in another currency than the account's:
		// the period is read, nothing is added.
		case errors.Is(err, banking.ErrPayoutsEmpty), errors.Is(err, banking.ErrCurrencyMismatch):
		case err != nil:
			return 0, 0, err
		default:
			added, known = imp.Added, imp.Known
		}
		s.Finished(now)
		return added, known, nil
	}
	until, err := src.AvailableUntil(ctx)
	if err != nil {
		return 0, 0, err
	}
	from, to, ok := s.Window(until)
	if !ok {
		s.UpToDate(now)
		return 0, 0, nil
	}
	runID, err := src.Start(ctx, from, to)
	if err != nil {
		return 0, 0, err
	}
	s.Started(runID, from, to)
	return 0, 0, nil
}

// source is the report source of the connection, with its key decrypted.
func (p *PayoutSyncs) source(ctx context.Context, connectionID string) (banking.PayoutReportSource, error) {
	var conn *integrations.Connection
	if err := tenant.WithTenant(ctx, p.db, func(ctx context.Context) error {
		var err error
		conn, err = p.conns.FindByID(ctx, connectionID)
		return err
	}); err != nil {
		return nil, err
	}
	if conn.Status == integrations.StatusDisconnected {
		return nil, banking.ErrPayoutSyncKeyRejected // disconnected: its key is gone
	}
	key, err := crypto.Decrypt(p.secret, conn.ConsumerSecretEncrypted)
	if err != nil {
		return nil, fmt.Errorf("payout report sync: decrypt key: %w", err)
	}
	return p.sources.NewPayoutReportSource(conn.Provider, key)
}

// payoutSyncCode is the code recorded for a failure: the error's own when
// it has one, else PAYOUT_SYNC_FAILED.
func payoutSyncCode(err error) string {
	if code, _, ok := errs.CodeOf(err); ok {
		return code
	}
	return banking.ErrPayoutSyncFailed.Code()
}
