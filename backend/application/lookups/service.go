// Package lookups holds the use cases of a shop's company lookups:
// checking EU VAT numbers with VIES and searching the Dutch KVK register.
// Owners and admins set them up; anyone signed in uses them once on. A
// lookup only runs when someone asks for it and sends only the number or
// the search term typed.
package lookups

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/lookups"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Lookups per shop per minute, VIES and KVK counted apart: far above
// what a person typing does, low enough to stay within the services'
// fair use.
const (
	defaultLimit  = 30
	defaultWindow = time.Minute
)

// Service is the shop's lookups.
type Service struct {
	db       *gorm.DB
	settings lookups.SettingsRepository
	checks   lookups.VATCheckRepository
	vies     lookups.VIES
	kvk      lookups.KVK
	secret   string
	outbox   eventrecord.Enqueuer
	now      func() time.Time
	limiter  *Limiter
}

func NewService(db *gorm.DB, settings lookups.SettingsRepository, checks lookups.VATCheckRepository, vies lookups.VIES, kvk lookups.KVK, secret string, outbox eventrecord.Enqueuer) *Service {
	s := &Service{db: db, settings: settings, checks: checks, vies: vies, kvk: kvk, secret: secret, outbox: outbox,
		now: func() time.Time { return time.Now().UTC() }}
	s.limiter = NewLimiter(defaultLimit, defaultWindow, func() time.Time { return s.now() })
	return s
}

// WithClock sets the clock, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// WithLimit sets how many lookups of each kind a shop may do per window.
func (s *Service) WithLimit(n int, window time.Duration) *Service {
	s.limiter = NewLimiter(n, window, func() time.Time { return s.now() })
	return s
}

// Availability is which lookups the shop's people can use now.
type Availability struct {
	VIES bool
	KVK  bool
}

// SettingsView is the shop's set-up as an owner or admin sees it: never
// the KVK key, only when it was set and its fingerprint.
type SettingsView struct {
	VIESEnabled    bool
	KVKEnabled     bool
	KVKEnvironment lookups.KVKEnvironment
	// KVKReady: on and a key set.
	KVKReady    bool
	KVKKeySetAt *time.Time
	// KVKKeyFingerprint identifies the key; "" without one, or when the
	// stored key no longer opens.
	KVKKeyFingerprint string
}

// VATCheckResult is VIES's answer for a number.
type VATCheckResult = lookups.VATCheck

const (
	changeSettings   = "settings"
	changeKeySet     = "kvk_key_set"
	changeKeyRemoved = "kvk_key_removed"
)

func admin(ctx context.Context) error {
	if !tenant.IsTenantAdmin(ctx) {
		return lookups.ErrForbidden
	}
	return nil
}

func (s *Service) load(ctx context.Context) (*lookups.Settings, error) {
	var st *lookups.Settings
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		st, err = s.settings.GetSettings(ctx)
		return err
	})
	return st, err
}

func (s *Service) key(st *lookups.Settings) string {
	if st.KVKKeyEncrypted == "" {
		return ""
	}
	key, err := crypto.Decrypt(s.secret, st.KVKKeyEncrypted)
	if err != nil {
		return ""
	}
	return key
}

func (s *Service) view(st *lookups.Settings) *SettingsView {
	v := &SettingsView{
		VIESEnabled: st.VIESEnabled, KVKEnabled: st.KVKEnabled, KVKEnvironment: st.KVKEnvironment,
		KVKReady: st.KVKReady(), KVKKeySetAt: st.KVKKeySetAt,
	}
	if key := s.key(st); key != "" {
		v.KVKKeyFingerprint = lookups.KVKKeyFingerprint(key)
	}
	return v
}

// Availability is which lookups are on, for anyone signed in.
func (s *Service) Availability(ctx context.Context) (Availability, error) {
	st, err := s.load(ctx)
	if err != nil {
		return Availability{}, fmt.Errorf("lookupAvailability: %w", err)
	}
	return Availability{VIES: st.VIESEnabled, KVK: st.KVKReady()}, nil
}

// Settings is the shop's set-up (owners and admins).
func (s *Service) Settings(ctx context.Context) (*SettingsView, error) {
	if err := admin(ctx); err != nil {
		return nil, err
	}
	st, err := s.load(ctx)
	if err != nil {
		return nil, fmt.Errorf("lookupSettings: %w", err)
	}
	return s.view(st), nil
}

func (s *Service) change(ctx context.Context, op, what string, apply func(st *lookups.Settings) error) (*SettingsView, error) {
	if err := admin(ctx); err != nil {
		return nil, err
	}
	var st *lookups.Settings
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		if st, err = s.settings.GetSettings(ctx); err != nil {
			return err
		}
		if err := apply(st); err != nil {
			return err
		}
		if err := s.settings.SaveSettings(ctx, st); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.LookupSettingsUpdated, tenant.IDFromContext(ctx), eventrecord.Data{
			"vies_enabled": st.VIESEnabled, "kvk_enabled": st.KVKEnabled, "kvk_environment": string(st.KVKEnvironment),
			"kvk_key_set": st.KVKKeyEncrypted != "", "change": what,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return s.view(st), nil
}

// UpdateSettings switches VIES and KVK on or off and picks the KVK
// environment.
func (s *Service) UpdateSettings(ctx context.Context, vies, kvk bool, env lookups.KVKEnvironment) (*SettingsView, error) {
	return s.change(ctx, "updateLookupSettings", changeSettings, func(st *lookups.Settings) error {
		return st.Update(vies, kvk, env, s.now())
	})
}

// SetKVKKey keeps the shop's KVK API key, sealed; it is never shown again.
func (s *Service) SetKVKKey(ctx context.Context, key string) (*SettingsView, error) {
	if err := admin(ctx); err != nil {
		return nil, err
	}
	key, err := lookups.CheckKVKKey(key)
	if err != nil {
		return nil, err
	}
	sealed, err := crypto.Encrypt(s.secret, key)
	if err != nil {
		return nil, fmt.Errorf("setKVKKey: %w", err)
	}
	return s.change(ctx, "setKVKKey", changeKeySet, func(st *lookups.Settings) error {
		st.SetKVKKey(sealed, s.now())
		return nil
	})
}

// RemoveKVKKey forgets the KVK API key.
func (s *Service) RemoveKVKKey(ctx context.Context) (*SettingsView, error) {
	return s.change(ctx, "removeKVKKey", changeKeyRemoved, func(st *lookups.Settings) error {
		st.RemoveKVKKey(s.now())
		return nil
	})
}

func (s *Service) access(st *lookups.Settings) (lookups.KVKAccess, error) {
	key := s.key(st)
	if key == "" {
		return lookups.KVKAccess{}, lookups.ErrKVKNotSetUp
	}
	return lookups.KVKAccess{Key: key, Environment: st.KVKEnvironment}, nil
}

// TestKVK tries the shop's key with KVK, also while KVK lookups are off,
// so it can be set up first. It searches for a number no business has.
func (s *Service) TestKVK(ctx context.Context) error {
	if err := admin(ctx); err != nil {
		return err
	}
	st, err := s.load(ctx)
	if err != nil {
		return fmt.Errorf("testKVK: %w", err)
	}
	a, err := s.access(st)
	if err != nil {
		return err
	}
	_, err = s.kvk.Search(ctx, a, lookups.KVKQuery{KVKNumber: "00000000"})
	return err
}

// CheckVAT asks VIES about a VAT number and keeps its answer for the
// number. VIES being down keeps nothing; the caller saves its form
// regardless.
func (s *Service) CheckVAT(ctx context.Context, raw string) (*VATCheckResult, error) {
	st, err := s.load(ctx)
	if err != nil {
		return nil, fmt.Errorf("checkVAT: %w", err)
	}
	if !st.VIESEnabled {
		return nil, lookups.ErrVIESOff
	}
	v, err := lookups.ParseVATNumber(raw)
	if err != nil {
		return nil, err
	}
	if !s.limiter.Allow("vies:" + tenant.IDFromContext(ctx)) {
		return nil, lookups.ErrVIESRateLimited
	}
	answer, err := s.vies.Check(ctx, v)
	if err != nil {
		return nil, err
	}
	c := lookups.NewVATCheck(tenant.IDFromContext(ctx), v, answer, s.now())
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		if err := s.checks.SaveCheck(ctx, c); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.VATCheckRecorded, tenant.IDFromContext(ctx),
			eventrecord.Data{"country": v.Country, "valid": c.Valid})
	})
	if err != nil {
		return nil, fmt.Errorf("checkVAT: %w", err)
	}
	return c, nil
}

// VATCheck is the latest answer kept for a number, ErrVATCheckNotFound
// when it was never checked.
func (s *Service) VATCheck(ctx context.Context, raw string) (*VATCheckResult, error) {
	number := lookups.NormalizeVATNumber(raw)
	var c *lookups.VATCheck
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		c, err = s.checks.GetCheck(ctx, number)
		return err
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Checks are the kept answers for numbers, by normalised number; for
// callers already in a tenant transaction or not.
func (s *Service) Checks(ctx context.Context, numbers []string) (map[string]lookups.VATCheck, error) {
	norm := make([]string, 0, len(numbers))
	for _, n := range numbers {
		if n = lookups.NormalizeVATNumber(n); n != "" {
			norm = append(norm, n)
		}
	}
	var out map[string]lookups.VATCheck
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.checks.Checks(ctx, norm)
		return err
	})
	return out, err
}

func (s *Service) kvkAccess(ctx context.Context) (lookups.KVKAccess, error) {
	st, err := s.load(ctx)
	if err != nil {
		return lookups.KVKAccess{}, err
	}
	if !st.KVKEnabled {
		return lookups.KVKAccess{}, lookups.ErrKVKOff
	}
	a, err := s.access(st)
	if err != nil {
		return lookups.KVKAccess{}, err
	}
	if !s.limiter.Allow("kvk:" + tenant.IDFromContext(ctx)) {
		return lookups.KVKAccess{}, lookups.ErrKVKRateLimited
	}
	return a, nil
}

// SearchKVK searches the KVK register by number or name. Nothing is kept.
func (s *Service) SearchKVK(ctx context.Context, raw string) ([]lookups.KVKResult, error) {
	q, err := lookups.ParseKVKQuery(raw)
	if err != nil {
		return nil, err
	}
	a, err := s.kvkAccess(ctx)
	if err != nil {
		return nil, err
	}
	return s.kvk.Search(ctx, a, q)
}

// KVKProfile is a business's details to fill a form with. Nothing is
// kept: what the person saves in the form is.
func (s *Service) KVKProfile(ctx context.Context, kvkNumber, establishment string) (*lookups.KVKProfile, error) {
	if err := lookups.CheckKVKNumber(kvkNumber); err != nil {
		return nil, err
	}
	if err := lookups.CheckEstablishmentNumber(establishment); err != nil {
		return nil, err
	}
	a, err := s.kvkAccess(ctx)
	if err != nil {
		return nil, err
	}
	return s.kvk.Profile(ctx, a, kvkNumber, establishment)
}
