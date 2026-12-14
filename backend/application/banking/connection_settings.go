package banking

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// SettingsView is a shop's connection settings as an owner or admin sees
// them: never the key itself, only when it was set and its fingerprint.
type SettingsView struct {
	Enabled            bool
	EnableBankingAppID string
	KeySetAt           *time.Time
	// KeyFingerprint identifies the key; "" without one, or when the
	// stored key no longer opens.
	KeyFingerprint string
	// RedirectURL is what the shop registers with its Enable Banking
	// application.
	RedirectURL string
	// What this installation can connect with at all.
	EnableBankingOffered bool
	RevolutOffered       bool
	// CleanupAfterDays is how long a consent never given, or ended, stays.
	CleanupAfterDays int
	// RevolutDrafts: suppliers can be paid through Revolut payment drafts,
	// from RevolutDraftsAccountID unless another is chosen.
	RevolutDrafts          bool
	RevolutDraftsAccountID string
	// RevolutDraftsOffered: this installation can make Revolut drafts.
	RevolutDraftsOffered bool
}

// What changed, for the settings event.
const (
	settingsChanged = "settings"
	keySet          = "key_set"
	keyRemoved      = "key_removed"
	// revolutDraftsChanged: paying through Revolut drafts was set.
	revolutDraftsChanged = "revolut_drafts"
)

func (s *Service) settingsAdmin(ctx context.Context) error {
	if s.settings == nil {
		return banking.ErrConnectionsOff
	}
	return admin(ctx)
}

func (s *Service) view(st *banking.ConnectionSettings) *SettingsView {
	v := &SettingsView{
		Enabled: st.Enabled, EnableBankingAppID: st.EnableBankingAppID, KeySetAt: st.EnableBankingKeySetAt,
		RedirectURL: s.feeds.RedirectURL, EnableBankingOffered: s.feeds.Consent != nil, RevolutOffered: s.feeds.Keys != nil,
		CleanupAfterDays: st.CleanupAfterDays, RevolutDrafts: st.RevolutDrafts, RevolutDraftsAccountID: st.RevolutDraftsAccountID,
		RevolutDraftsOffered: s.feeds.Drafts != nil,
	}
	if st.EnableBankingKeyEncrypted != "" {
		if key, err := crypto.Decrypt(s.feeds.Secret, st.EnableBankingKeyEncrypted); err == nil {
			v.KeyFingerprint, _ = banking.KeyFingerprint(key)
		}
	}
	return v
}

// ConnectionSettings is the shop's set-up (owners and admins).
func (s *Service) ConnectionSettings(ctx context.Context) (*SettingsView, error) {
	if err := s.settingsAdmin(ctx); err != nil {
		return nil, err
	}
	st, err := s.loadSettings(ctx)
	if err != nil {
		return nil, err
	}
	return s.view(st), nil
}

// changeSettings applies change to the shop's settings and records it.
func (s *Service) changeSettings(ctx context.Context, op, what string, change func(st *banking.ConnectionSettings) error) (*SettingsView, error) {
	if err := s.settingsAdmin(ctx); err != nil {
		return nil, err
	}
	var st *banking.ConnectionSettings
	err := s.run(ctx, op, func(ctx context.Context) error {
		var err error
		if st, err = s.settings.GetSettings(ctx); err != nil {
			return err
		}
		if err := change(st); err != nil {
			return err
		}
		if err := s.settings.SaveSettings(ctx, st); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankConnectionSettingsUpdated, tenant.IDFromContext(ctx), eventrecord.Data{
			"enabled": st.Enabled, "enable_banking": st.ReadyForEnableBanking(), "change": what,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.view(st), nil
}

// UpdateConnectionSettings switches the shop's connections on or off,
// sets its Enable Banking application id ("" leaves Enable Banking out)
// and how many days abandoned consents stay.
func (s *Service) UpdateConnectionSettings(ctx context.Context, enabled bool, appID string, cleanupDays int) (*SettingsView, error) {
	return s.changeSettings(ctx, "updateBankConnectionSettings", settingsChanged, func(st *banking.ConnectionSettings) error {
		return st.Update(enabled, appID, cleanupDays, s.now().UTC())
	})
}

// SetEnableBankingKey keeps the application's private key, sealed. The
// key is checked first; it is never shown again.
func (s *Service) SetEnableBankingKey(ctx context.Context, keyPEM string) (*SettingsView, error) {
	if err := s.settingsAdmin(ctx); err != nil {
		return nil, err
	}
	keyPEM = strings.TrimSpace(keyPEM) + "\n"
	if _, err := banking.KeyFingerprint(keyPEM); err != nil {
		return nil, err
	}
	sealed, err := crypto.Encrypt(s.feeds.Secret, keyPEM)
	if err != nil {
		return nil, err
	}
	return s.changeSettings(ctx, "setEnableBankingKey", keySet, func(st *banking.ConnectionSettings) error {
		st.SetEnableBankingKey(sealed, s.now().UTC())
		return nil
	})
}

// RemoveEnableBankingKey forgets the application's key; consents can't be
// asked for or read until a key is set again.
func (s *Service) RemoveEnableBankingKey(ctx context.Context) (*SettingsView, error) {
	return s.changeSettings(ctx, "removeEnableBankingKey", keyRemoved, func(st *banking.ConnectionSettings) error {
		st.RemoveEnableBankingKey(s.now().UTC())
		return nil
	})
}

// CheckEnableBanking tries the shop's application with Enable Banking,
// also while connections are off, so it can be set up before going live.
func (s *Service) CheckEnableBanking(ctx context.Context) error {
	if err := s.settingsAdmin(ctx); err != nil {
		return err
	}
	st, err := s.loadSettings(ctx)
	if err != nil {
		return err
	}
	app, err := s.enableBankingApp(st)
	if err != nil {
		return err
	}
	if s.feeds.Check == nil {
		return banking.ErrConnectionNotSetUp
	}
	return feedErr(s.feeds.Check(ctx, app))
}
