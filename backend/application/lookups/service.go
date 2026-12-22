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
// fair use. The KVK website search is also capped for all shops together (per API
// instance), to stay a polite visitor of a site that offers no API.
const (
	defaultLimit  = 30
	defaultWindow = time.Minute
	websiteKey    = "kvk-website"
	// websiteCheckQuery is what the settings check searches for: a
	// common word, so no one's data is sent.
	websiteCheckQuery = "bakkerij"
)

// Service is the shop's lookups.
type Service struct {
	db       *gorm.DB
	settings lookups.SettingsRepository
	checks   lookups.VATCheckRepository
	vies     lookups.VIES
	kvk      lookups.KVK
	website  lookups.KVKWebsite
	secret   string
	outbox   eventrecord.Enqueuer
	now      func() time.Time
	limiter  *Limiter
}

// NewService is the shop's lookups; website is the experimental KVK
// website search, used only by shops that switch it on.
func NewService(db *gorm.DB, settings lookups.SettingsRepository, checks lookups.VATCheckRepository, vies lookups.VIES, kvk lookups.KVK,
	website lookups.KVKWebsite, secret string, outbox eventrecord.Enqueuer) *Service {
	s := &Service{db: db, settings: settings, checks: checks, vies: vies, kvk: kvk, website: website, secret: secret, outbox: outbox,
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
	// KVKSource is where KVK searches go; KVKSourceWebsite is the
	// experimental website search.
	KVKSource lookups.KVKSource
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
	// KVKWebsiteEnabled: the experimental KVK website search is on.
	KVKWebsiteEnabled bool
	// KVKSource is where KVK searches go now.
	KVKSource lookups.KVKSource
}

// VATCheckResult is VIES's answer for a number.
type VATCheckResult = lookups.VATCheck

const (
	changeSettings   = "settings"
	changeKeySet     = "kvk_key_set"
	changeKeyRemoved = "kvk_key_removed"
	changeWebsiteOn  = "kvk_website_enabled"
	changeWebsiteOff = "kvk_website_disabled"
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
		KVKReady: st.KVKReady(), KVKKeySetAt: st.KVKKeySetAt, KVKWebsiteEnabled: st.KVKWebsiteEnabled, KVKSource: st.KVKSource(),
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
	src := st.KVKSource()
	return Availability{VIES: st.VIESEnabled, KVK: src != lookups.KVKSourceNone, KVKSource: src}, nil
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
		before := *st
		if err := apply(st); err != nil {
			return err
		}
		if err := s.settings.SaveSettings(ctx, st); err != nil {
			return err
		}
		changes := eventrecord.NewChanges().
			Set("vies_enabled", before.VIESEnabled, st.VIESEnabled).
			Set("kvk_enabled", before.KVKEnabled, st.KVKEnabled).
			Set("kvk_environment", string(before.KVKEnvironment), string(st.KVKEnvironment)).
			Set("kvk_key_set", before.KVKKeyEncrypted != "", st.KVKKeyEncrypted != "").
			Set("kvk_website_enabled", before.KVKWebsiteEnabled, st.KVKWebsiteEnabled)
		return eventrecord.Record(ctx, s.outbox, events.LookupSettingsUpdated, tenant.IDFromContext(ctx), eventrecord.Data{
			"vies_enabled": st.VIESEnabled, "kvk_enabled": st.KVKEnabled, "kvk_environment": string(st.KVKEnvironment),
			"kvk_key_set": st.KVKKeyEncrypted != "", "kvk_website_enabled": st.KVKWebsiteEnabled, "change": what,
		}, changes)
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

// SetKVKWebsite switches the experimental KVK website search on or off.
// It is used only while the official API is not ready.
func (s *Service) SetKVKWebsite(ctx context.Context, on bool) (*SettingsView, error) {
	what := changeWebsiteOff
	if on {
		what = changeWebsiteOn
	}
	return s.change(ctx, "setKVKWebsite", what, func(st *lookups.Settings) error {
		st.SetKVKWebsite(on, s.now())
		return nil
	})
}

// CheckKVKWebsite runs a sample search through the KVK website, also
// while it is off, so an owner or admin can see whether it works from this
// server before relying on it. It searches a common word, never anyone's
// data.
func (s *Service) CheckKVKWebsite(ctx context.Context) error {
	if err := admin(ctx); err != nil {
		return err
	}
	if err := s.allowWebsite(ctx); err != nil {
		return err
	}
	_, err := s.website.Search(ctx, lookups.KVKQuery{Name: websiteCheckQuery})
	return err
}

func (s *Service) allowWebsite(ctx context.Context) error {
	if !s.limiter.Allow("kvk:"+tenant.IDFromContext(ctx)) || !s.limiter.Allow(websiteKey) {
		return lookups.ErrKVKRateLimited
	}
	return nil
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

// kvkSource is where the shop's KVK searches go, with the key for the
// official API, once the per-shop (and for the website, overall) limit
// allows another search. The official API is used when it is ready, the
// website search when it is on, else nothing; a failing API search never
// moves on to the website.
func (s *Service) kvkSource(ctx context.Context) (lookups.KVKSource, lookups.KVKAccess, error) {
	st, err := s.load(ctx)
	if err != nil {
		return lookups.KVKSourceNone, lookups.KVKAccess{}, err
	}
	switch src := st.KVKSource(); src {
	case lookups.KVKSourceAPI:
		a, err := s.access(st)
		if err != nil {
			return src, a, err
		}
		if !s.limiter.Allow("kvk:" + tenant.IDFromContext(ctx)) {
			return src, a, lookups.ErrKVKRateLimited
		}
		return src, a, nil
	case lookups.KVKSourceWebsite:
		return src, lookups.KVKAccess{}, s.allowWebsite(ctx)
	}
	if !st.KVKEnabled {
		return lookups.KVKSourceNone, lookups.KVKAccess{}, lookups.ErrKVKOff
	}
	return lookups.KVKSourceNone, lookups.KVKAccess{}, lookups.ErrKVKNotSetUp
}

// SearchKVK searches the KVK register by number or name. Nothing is kept.
func (s *Service) SearchKVK(ctx context.Context, raw string) ([]lookups.KVKResult, error) {
	q, err := lookups.ParseKVKQuery(raw)
	if err != nil {
		return nil, err
	}
	src, a, err := s.kvkSource(ctx)
	if err != nil {
		return nil, err
	}
	if src == lookups.KVKSourceWebsite {
		return s.website.Search(ctx, q)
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
	src, a, err := s.kvkSource(ctx)
	if err != nil {
		return nil, err
	}
	if src == lookups.KVKSourceWebsite {
		return s.website.Profile(ctx, kvkNumber, establishment)
	}
	return s.kvk.Profile(ctx, a, kvkNumber, establishment)
}
