package emailin

import (
	"context"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Which mails become documents. A mail with a document attached (a PDF,
// an image, an XML e-invoice) always does, unless its sender is ignored.
// A mail with only text needs a reason: it reads like a bill (LooksLikeBill)
// or it comes from a known supplier. Any other mail is skipped: marked
// read and moved like the others, and listed among the skipped mails.

var (
	ErrInvalidSender  = errs.New("EMAIL_IN_INVALID_SENDER", "a sender to ignore is an email address or a domain name")
	ErrSenderNotFound = errs.New("EMAIL_IN_SENDER_NOT_FOUND", "this sender is not on the ignore list")
)

// SkipReason says why a mail became no document.
type SkipReason string

const (
	// SkipIgnoredSender: the sender, or its domain, is on the ignore list.
	SkipIgnoredSender SkipReason = "ignored_sender"
	// SkipNotABill: the mail has no document and does not read like a bill.
	SkipNotABill SkipReason = "not_a_bill"
)

// IgnoredSender is an address, or a whole domain, whose mails are skipped.
type IgnoredSender struct {
	ID       string
	TenantID string
	// Sender is a lower-case address (name@example.com) or domain
	// (example.com, which takes its subdomains too).
	Sender    string
	CreatedAt time.Time
}

// IsDomain reports whether the entry is a whole domain.
func (s IgnoredSender) IsDomain() bool { return !strings.Contains(s.Sender, "@") }

// Skipped is a mail that became no document.
type Skipped struct {
	// Key is the mail's emailin.Key.
	Key        string
	From       string
	Subject    string
	ReceivedAt *time.Time
	Reason     SkipReason
	CreatedAt  time.Time
}

const (
	maxSender  = 320
	maxSubject = 500
	// SkippedKeptFor is how long a skipped mail stays listed.
	SkippedKeptFor = 90 * 24 * time.Hour
	// SkippedShown is how many skipped mails the list shows, newest first.
	SkippedShown = 50
)

// NewSkipped keeps a skipped mail's sender and subject, one line each and
// cut to their limits.
func NewSkipped(key string, m Message, reason SkipReason, now time.Time) Skipped {
	s := Skipped{Key: key, From: oneLine(m.From, maxSender), Subject: oneLine(m.Subject, maxSubject), Reason: reason, CreatedAt: now}
	if !m.Date.IsZero() {
		r := m.Date.UTC()
		s.ReceivedAt = &r
	}
	return s
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max])
	}
	return s
}

// Address is the lower-case address of a From header ("Name <a@b.com>"
// or "a@b.com"); "" when it holds none.
func Address(from string) string {
	if a, err := mail.ParseAddress(strings.TrimSpace(from)); err == nil {
		return strings.ToLower(a.Address)
	}
	return ""
}

// DomainOf is the domain of an address; "" when it has none.
func DomainOf(address string) string {
	if i := strings.LastIndexByte(address, '@'); i >= 0 {
		return address[i+1:]
	}
	return ""
}

var domainName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

// NormalizeSender reads an entry of the ignore list as typed: an address
// (also "Name <a@b.com>") or a domain (also "@b.com"), lower-cased.
func NormalizeSender(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if strings.HasPrefix(s, "@") {
		s = s[1:]
	}
	if s == "" || utf8.RuneCountInString(s) > maxSender {
		return "", ErrInvalidSender
	}
	if !strings.Contains(s, "@") {
		if !domainName.MatchString(s) {
			return "", ErrInvalidSender
		}
		return s, nil
	}
	a := Address(s)
	if a == "" || strings.Count(a, "@") != 1 || !domainName.MatchString(DomainOf(a)) {
		return "", ErrInvalidSender
	}
	return a, nil
}

// Ignored reports whether mail from address is skipped by the list: its
// exact address, or its domain or a parent domain of it, is on it.
func Ignored(list []string, address string) bool {
	if address == "" {
		return false
	}
	domain := DomainOf(address)
	for _, e := range list {
		if e == address {
			return true
		}
		if !strings.Contains(e, "@") && (domain == e || strings.HasSuffix(domain, "."+e)) {
			return true
		}
	}
	return false
}

// billWords are the words of a bill in Dutch, English, Portuguese and
// German, as whole words (and their plurals): "billing" or "bonus" are
// none.
var billWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:factuur|facturen|rekening|rekeningen|nota|notas|bon|bonnen|kassabon|kassabonnen|` +
	`invoice|invoices|receipt|receipts|bill|bills|fatura|faturas|recibo|recibos|rechnung|rechnungen|quittung|quittungen|beleg|belege)(?:[^\p{L}\p{N}]|$)`)

// amounts are sums of money with their currency, before or after, and
// with cents: "€ 12,34", "EUR 12.34", "1.234,50 EUR".
var amounts = regexp.MustCompile(`(?i)(?:(?:€|£|\$|\b(?:eur|usd|gbp|brl|chf)\b)\s?-?\d{1,3}(?:[.,\s]?\d{3})*[.,]\d{2}\b)|` +
	`(?:\b\d{1,3}(?:[.,\s]?\d{3})*[.,]\d{2}\s?(?:€|£|\b(?:eur|usd|gbp|brl|chf)\b))`)

// LooksLikeBill reports whether a mail without documents reads like a
// bill: a bill word in its subject or text, or an amount of money in its
// text.
func LooksLikeBill(subject, text string) bool {
	return billWords.MatchString(subject) || billWords.MatchString(text) || amounts.MatchString(subject) || amounts.MatchString(text)
}

// SenderRepository keeps a shop's ignore list and knows its suppliers'
// addresses; RLS scopes it to the tenant in ctx.
type SenderRepository interface {
	// ListIgnored is the list, in the order the entries were added.
	ListIgnored(ctx context.Context) ([]IgnoredSender, error)
	// AddIgnored adds an entry; one on the list already is kept as it is
	// and returned.
	AddIgnored(ctx context.Context, s *IgnoredSender) error
	// DeleteIgnored removes an entry; ErrSenderNotFound when none has id.
	DeleteIgnored(ctx context.Context, id string) error
	// KnownSupplier reports whether mail from address comes from a known
	// supplier: one whose email address has its domain, or a document
	// mailed before from its domain was a supplier's.
	KnownSupplier(ctx context.Context, address string) (bool, error)
}

// SkippedRepository keeps the mails that became no document for a while.
type SkippedRepository interface {
	// RecordSkipped keeps the mail; one kept before is left as it is.
	RecordSkipped(ctx context.Context, s Skipped) error
	// ListSkipped is the newest limit mails.
	ListSkipped(ctx context.Context, limit int) ([]Skipped, error)
	// PruneSkipped forgets the mails skipped before.
	PruneSkipped(ctx context.Context, before time.Time) error
}
