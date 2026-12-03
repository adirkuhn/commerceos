// Package emailin is a shop's mailbox for incoming documents: suppliers
// (or the shop itself) send or forward invoices and receipts to it, and
// every unread mail becomes one or more draft incoming documents.
package emailin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrNotFound         = errs.New("EMAIL_IN_NOT_FOUND", "no mailbox is set up for incoming documents")
	ErrForbidden        = errs.New("EMAIL_IN_FORBIDDEN", "only an owner or admin can set up the mailbox for incoming documents")
	ErrHostRequired     = errs.New("EMAIL_IN_HOST_REQUIRED", "the mail server's host name is required")
	ErrInvalidPort      = errs.New("EMAIL_IN_INVALID_PORT", "the port is a number from 1 to 65535")
	ErrInvalidSecurity  = errs.New("EMAIL_IN_INVALID_SECURITY", "the connection is tls, starttls or none")
	ErrUsernameRequired = errs.New("EMAIL_IN_USERNAME_REQUIRED", "the mailbox's user name is required")
	ErrPasswordRequired = errs.New("EMAIL_IN_PASSWORD_REQUIRED", "the mailbox's password is required")
	ErrInvalidFolder    = errs.New("EMAIL_IN_INVALID_FOLDER", "a folder name is one line of at most 200 characters, and the processed folder is another folder")
	ErrConnectFailed    = errs.NewWithCause("EMAIL_IN_CONNECT_FAILED", "the mail server could not be reached")
	ErrLoginFailed      = errs.NewWithCause("EMAIL_IN_LOGIN_FAILED", "the mail server refused the user name or password")
	ErrFolderMissing    = errs.NewWithCause("EMAIL_IN_FOLDER_MISSING", "the mail server has no such folder")
	ErrMailUnreadable   = errs.New("EMAIL_IN_MAIL_UNREADABLE", "a mail could not be read")
	ErrFailed           = errs.New("EMAIL_IN_FAILED", "the mailbox could not be read")
	ErrPasswordUnusable = errs.New("EMAIL_IN_PASSWORD_UNUSABLE", "the stored password can no longer be read; enter it again")
)

// Security is how the connection to the mail server is protected.
type Security string

const (
	SecurityTLS      Security = "tls"
	SecurityStartTLS Security = "starttls"
	SecurityNone     Security = "none"
)

func (s Security) Valid() bool {
	return s == SecurityTLS || s == SecurityStartTLS || s == SecurityNone
}

const (
	// DefaultFolder is where new mail is read from.
	DefaultFolder = "INBOX"
	maxHost       = 253
	maxUsername   = 320
	maxFolder     = 200
	// firstBackoff is the wait after the first failed check; it doubles
	// with every failure after it, up to maxBackoff.
	firstBackoff = 5 * time.Minute
	maxBackoff   = 6 * time.Hour
)

// Mailbox is a shop's IMAP mailbox. The password is kept encrypted.
type Mailbox struct {
	TenantID string
	// Enabled false keeps the settings but reads no mail.
	Enabled           bool
	Host              string
	Port              int
	Security          Security
	Username          string
	PasswordEncrypted string
	// Folder is read for unread mail.
	Folder string
	// ProcessedFolder is where read mail is moved; "" only marks it read.
	ProcessedFolder string
	// Failures counts the checks that failed in a row; NextAttemptAt is
	// when the next one may run (nil: on the next round).
	Failures      int
	NextAttemptAt *time.Time
	LastCheckedAt *time.Time
	// LastErrorCode is the last failure's error code, "" after a success.
	LastErrorCode string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Input is the mailbox as entered. Password nil keeps the stored one.
type Input struct {
	Enabled         bool
	Host            string
	Port            int
	Security        Security
	Username        string
	Password        *string
	Folder          string
	ProcessedFolder string
}

// Normalized trims the input and fills the default folder.
func (in Input) Normalized() Input {
	in.Host = strings.TrimSpace(in.Host)
	in.Username = strings.TrimSpace(in.Username)
	in.Folder = strings.TrimSpace(in.Folder)
	if in.Folder == "" {
		in.Folder = DefaultFolder
	}
	in.ProcessedFolder = strings.TrimSpace(in.ProcessedFolder)
	return in
}

// Validate checks the input; hasPassword says a password is stored.
func (in Input) Validate(hasPassword bool) error {
	switch {
	case in.Host == "" || utf8.RuneCountInString(in.Host) > maxHost || strings.ContainsAny(in.Host, " \t\r\n/"):
		return ErrHostRequired
	case in.Port < 1 || in.Port > 65535:
		return ErrInvalidPort
	case !in.Security.Valid():
		return ErrInvalidSecurity
	case in.Username == "" || utf8.RuneCountInString(in.Username) > maxUsername:
		return ErrUsernameRequired
	case (in.Password == nil && !hasPassword) || (in.Password != nil && *in.Password == ""):
		return ErrPasswordRequired
	case !validFolder(in.Folder) || (in.ProcessedFolder != "" && (!validFolder(in.ProcessedFolder) || strings.EqualFold(in.ProcessedFolder, in.Folder))):
		return ErrInvalidFolder
	}
	return nil
}

func validFolder(f string) bool {
	return f != "" && utf8.RuneCountInString(f) <= maxFolder && !strings.ContainsAny(f, "\r\n")
}

// Apply takes the input's settings; a changed connection starts afresh,
// with no failures held against it.
func (m *Mailbox) Apply(in Input, passwordEncrypted string, now time.Time) {
	m.Enabled, m.Host, m.Port, m.Security, m.Username = in.Enabled, in.Host, in.Port, in.Security, in.Username
	if passwordEncrypted != "" {
		m.PasswordEncrypted = passwordEncrypted
	}
	m.Folder, m.ProcessedFolder = in.Folder, in.ProcessedFolder
	m.Failures, m.NextAttemptAt, m.LastErrorCode = 0, nil, ""
	if m.CreatedAt.IsZero() {
		m.CreatedAt = now
	}
	m.UpdatedAt = now
}

// Due reports whether the mailbox is to be read now.
func (m Mailbox) Due(now time.Time) bool {
	return m.Enabled && (m.NextAttemptAt == nil || !now.Before(*m.NextAttemptAt))
}

// Succeeded records a check that worked.
func (m *Mailbox) Succeeded(now time.Time) {
	m.Failures, m.NextAttemptAt, m.LastErrorCode = 0, nil, ""
	m.LastCheckedAt = &now
}

// Failed records a check that failed and puts the next one off, longer
// after every failure in a row. It reports whether this is the first
// failure of a run -- when the shop is told.
func (m *Mailbox) Failed(now time.Time, code string) (first bool) {
	m.Failures++
	wait := firstBackoff
	for i := 1; i < m.Failures && wait < maxBackoff; i++ {
		wait *= 2
	}
	if wait > maxBackoff {
		wait = maxBackoff
	}
	next := now.Add(wait)
	m.NextAttemptAt, m.LastCheckedAt, m.LastErrorCode = &next, &now, code
	return m.Failures == 1
}

// Repository stores a shop's mailbox; RLS scopes it to the tenant in ctx,
// except ListDue, which a super-admin context runs across shops.
type Repository interface {
	Get(ctx context.Context) (*Mailbox, error)
	Save(ctx context.Context, m *Mailbox) error
	Delete(ctx context.Context) error
	// SaveState keeps only a check's outcome (failures, next attempt,
	// last check, last error), never the settings, which may have changed
	// while the mailbox was read.
	SaveState(ctx context.Context, m Mailbox) error
	ListDue(ctx context.Context, now time.Time) ([]Mailbox, error)
}

// Key is what tells a mail apart from every other: a hash of its
// Message-ID, or of the whole mail when it has none. Only the hash is
// kept.
func Key(messageID string, raw []byte) string {
	id := strings.ToLower(strings.Trim(strings.TrimSpace(messageID), "<>"))
	var sum [32]byte
	if id != "" {
		sum = sha256.Sum256([]byte("id:" + id))
	} else {
		sum = sha256.Sum256(append([]byte("raw:"), raw...))
	}
	return hex.EncodeToString(sum[:])
}
