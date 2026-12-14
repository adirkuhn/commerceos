package banking

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"regexp"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrConnectionAppID       = errs.New("BANK_CONNECTION_INVALID_APP_ID", "the Enable Banking application id is the id Enable Banking shows for the application")
	ErrConnectionCleanupDays = errs.New("BANK_CONNECTION_CLEANUP_DAYS", "abandoned connections are cleared after 1 to 365 days")
	ErrConnectionKeyInvalid  = errs.New("BANK_CONNECTION_INVALID_KEY", "the key is not a PEM-encoded RSA private key of at least 2048 bits")
)

// maxKeyPEM bounds an uploaded key file; an RSA key of 4096 bits is
// about 3.3 KB.
const maxKeyPEM = 16 << 10

// minKeyBits is the smallest RSA key Enable Banking signs with.
const minKeyBits = 2048

var appIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ConnectionSettings is a shop's own set-up for live bank connections,
// made by an owner or admin. While Enabled is false nothing is read,
// Revolut Business keys included. Enable Banking also needs the shop's
// application: its id and its private key, which is kept sealed.
type ConnectionSettings struct {
	TenantID                  string
	Enabled                   bool
	EnableBankingAppID        string
	EnableBankingKeyEncrypted string
	EnableBankingKeySetAt     *time.Time
	// CleanupAfterDays is how long a consent never finished, or ended,
	// stays before it is cleared away.
	CleanupAfterDays int
	// RevolutDrafts offers paying suppliers through a Revolut payment
	// draft, approved and sent in Revolut itself.
	RevolutDrafts bool
	// RevolutDraftsAccountID is the financial account (read through a
	// Revolut connection) a draft pays from unless another is chosen; ""
	// for none.
	RevolutDraftsAccountID string
	UpdatedAt              time.Time
}

// DefaultCleanupDays is how long abandoned connections stay by default.
const DefaultCleanupDays = 30

// CleanupAfter is CleanupAfterDays as a duration.
func (s ConnectionSettings) CleanupAfter() time.Duration {
	return time.Duration(s.CleanupAfterDays) * 24 * time.Hour
}

// DefaultConnectionSettings is a shop that set nothing up: switched off.
func DefaultConnectionSettings(tenantID string) *ConnectionSettings {
	return &ConnectionSettings{TenantID: tenantID, CleanupAfterDays: DefaultCleanupDays}
}

// Update switches connections on or off and sets the Enable Banking
// application id; an empty id leaves Enable Banking out.
func (s *ConnectionSettings) Update(enabled bool, appID string, cleanupDays int, now time.Time) error {
	if cleanupDays < 1 || cleanupDays > 365 {
		return ErrConnectionCleanupDays
	}
	appID = strings.TrimSpace(appID)
	if appID != "" && !appIDPattern.MatchString(appID) {
		return ErrConnectionAppID
	}
	s.Enabled, s.EnableBankingAppID, s.CleanupAfterDays, s.UpdatedAt = enabled, strings.ToLower(appID), cleanupDays, now
	return nil
}

// SetRevolutDrafts offers Revolut payment drafts or not, paid from the
// account unless another is chosen ("" for none). Whether the account is
// read through Revolut is the caller's check.
func (s *ConnectionSettings) SetRevolutDrafts(offered bool, accountID string, now time.Time) {
	s.RevolutDrafts, s.RevolutDraftsAccountID, s.UpdatedAt = offered, strings.TrimSpace(accountID), now
}

// SetEnableBankingKey keeps the application's sealed private key.
func (s *ConnectionSettings) SetEnableBankingKey(encrypted string, now time.Time) {
	s.EnableBankingKeyEncrypted, s.EnableBankingKeySetAt, s.UpdatedAt = encrypted, &now, now
}

// RemoveEnableBankingKey forgets the application's key.
func (s *ConnectionSettings) RemoveEnableBankingKey(now time.Time) {
	s.EnableBankingKeyEncrypted, s.EnableBankingKeySetAt, s.UpdatedAt = "", nil, now
}

// ReadyForEnableBanking says whether consents can be asked for.
func (s ConnectionSettings) ReadyForEnableBanking() bool {
	return s.EnableBankingAppID != "" && s.EnableBankingKeyEncrypted != ""
}

// KeyFingerprint checks a PEM-encoded RSA private key (PKCS#1 or PKCS#8)
// and returns what identifies it without showing it: the first 16 bytes
// of the SHA-256 of its public key, as hex pairs.
func KeyFingerprint(keyPEM string) (string, error) {
	if len(keyPEM) > maxKeyPEM {
		return "", ErrConnectionKeyInvalid
	}
	block, _ := pem.Decode([]byte(keyPEM))
	if block == nil {
		return "", ErrConnectionKeyInvalid
	}
	var key *rsa.PrivateKey
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		key = k
	} else if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		key, _ = parsed.(*rsa.PrivateKey)
	}
	if key == nil || key.N.BitLen() < minKeyBits {
		return "", ErrConnectionKeyInvalid
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", ErrConnectionKeyInvalid
	}
	sum := sha256.Sum256(der)
	pairs := make([]string, 16)
	for i := range pairs {
		pairs[i] = hex.EncodeToString(sum[i : i+1])
	}
	return strings.Join(pairs, ":"), nil
}

// ConnectionSettingsRepository keeps each shop's set-up, in the caller's
// tenant transaction.
type ConnectionSettingsRepository interface {
	// GetSettings returns the shop's settings, DefaultConnectionSettings
	// when it never saved any.
	GetSettings(ctx context.Context) (*ConnectionSettings, error)
	SaveSettings(ctx context.Context, s *ConnectionSettings) error
}
