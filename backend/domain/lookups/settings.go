// Package lookups is a shop's company lookups: checking an EU VAT number
// with VIES and finding a Dutch business in the KVK (Chamber of Commerce)
// register. Both are off until an owner or admin switches them on, and a
// lookup only runs when someone asks for it: it sends only the number or
// the search term typed.
package lookups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

// KVKEnvironment is which KVK API a shop's key is for.
type KVKEnvironment string

const (
	KVKProduction KVKEnvironment = "production"
	// KVKTest is KVK's test API with its made-up companies.
	KVKTest KVKEnvironment = "test"
)

func (e KVKEnvironment) valid() bool { return e == KVKProduction || e == KVKTest }

// maxKVKKey bounds a pasted API key; KVK keys are about 40 characters.
const (
	minKVKKey = 8
	maxKVKKey = 200
)

// Settings is a shop's lookup set-up. The KVK API key is kept sealed
// (internal/crypto) and never shown again.
type Settings struct {
	TenantID        string
	VIESEnabled     bool
	KVKEnabled      bool
	KVKEnvironment  KVKEnvironment
	KVKKeyEncrypted string
	KVKKeySetAt     *time.Time
	// KVKWebsiteEnabled lets KVK searches use the public search of the
	// KVK website while the official API is not ready. Experimental and
	// unofficial: it may stop working or be blocked at any time.
	KVKWebsiteEnabled bool
	UpdatedAt         time.Time
}

// KVKSource is where a shop's KVK searches go.
type KVKSource string

const (
	// KVKSourceNone: KVK cannot be searched.
	KVKSourceNone KVKSource = ""
	// KVKSourceAPI is the official KVK API with the shop's key.
	KVKSourceAPI KVKSource = "api"
	// KVKSourceWebsite is the public search of the KVK website.
	KVKSourceWebsite KVKSource = "website"
)

// DefaultSettings is a shop that set nothing up: both lookups off.
func DefaultSettings(tenantID string) *Settings {
	return &Settings{TenantID: tenantID, KVKEnvironment: KVKProduction}
}

// Update switches the lookups on or off and picks the KVK environment.
func (s *Settings) Update(vies, kvk bool, env KVKEnvironment, now time.Time) error {
	if !env.valid() {
		return ErrKVKEnvironment
	}
	s.VIESEnabled, s.KVKEnabled, s.KVKEnvironment, s.UpdatedAt = vies, kvk, env, now
	return nil
}

// SetKVKKey keeps the sealed KVK API key.
func (s *Settings) SetKVKKey(encrypted string, now time.Time) {
	s.KVKKeyEncrypted, s.KVKKeySetAt, s.UpdatedAt = encrypted, &now, now
}

// RemoveKVKKey forgets the KVK API key.
func (s *Settings) RemoveKVKKey(now time.Time) {
	s.KVKKeyEncrypted, s.KVKKeySetAt, s.UpdatedAt = "", nil, now
}

// SetKVKWebsite switches the KVK website search on or off.
func (s *Settings) SetKVKWebsite(on bool, now time.Time) {
	s.KVKWebsiteEnabled, s.UpdatedAt = on, now
}

// KVKSource is where KVK searches go: the official API when it is ready,
// else the website search when it is on, else nowhere. A failing API
// search never moves on to the website.
func (s Settings) KVKSource() KVKSource {
	switch {
	case s.KVKReady():
		return KVKSourceAPI
	case s.KVKWebsiteEnabled:
		return KVKSourceWebsite
	default:
		return KVKSourceNone
	}
}

// KVKReady says whether KVK can be searched: on, with a key.
func (s Settings) KVKReady() bool { return s.KVKEnabled && s.KVKKeyEncrypted != "" }

// CheckKVKKey trims a pasted KVK API key and checks it looks like one:
// printable ASCII without spaces.
func CheckKVKKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if len(key) < minKVKKey || len(key) > maxKVKKey {
		return "", ErrKVKKeyInvalid
	}
	for _, r := range key {
		if r <= ' ' || r > '~' {
			return "", ErrKVKKeyInvalid
		}
	}
	return key, nil
}

// KVKKeyFingerprint identifies a key without showing it: the first 8
// bytes of its SHA-256, as hex pairs.
func KVKKeyFingerprint(key string) string {
	sum := sha256.Sum256([]byte(key))
	pairs := make([]string, 8)
	for i := range pairs {
		pairs[i] = hex.EncodeToString(sum[i : i+1])
	}
	return strings.Join(pairs, ":")
}

// SettingsRepository keeps each shop's set-up, in the caller's tenant
// transaction.
type SettingsRepository interface {
	// GetSettings returns the shop's settings, DefaultSettings when it
	// never saved any.
	GetSettings(ctx context.Context) (*Settings, error)
	SaveSettings(ctx context.Context, s *Settings) error
}
