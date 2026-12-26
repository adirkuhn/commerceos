// Package sendstate is where a document's send is between asking for it
// and its email having gone: shared by invoices and by quotes and order
// confirmations (docsend). An email is claimed before it goes out, so a
// second request, a scheduler run or a cancel sees it is taken; then it
// ends sent or failed. The state is read from when each of those
// happened, never stored.
package sendstate

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"time"
)

// State is where a send stands.
type State string

const (
	// Planned waits for its time.
	Planned State = "planned"
	// Sending is going out now.
	Sending State = "sending"
	// Unknown was claimed StuckAfter ago and never ended: it may or may
	// not have gone out. It is never sent again by itself.
	Unknown State = "unknown"
	Sent    State = "sent"
	Failed  State = "failed"
	// Cancelled was planned and stopped before its time.
	Cancelled State = "cancelled"
)

// StuckAfter is how long a claimed email may take before it is shown as
// unknown.
const StuckAfter = 15 * time.Minute

// MaxKey bounds an idempotency key.
const MaxKey = 100

// Times is when a send was planned for, claimed, and ended.
type Times struct {
	Scheduled, Claimed, Sent, Failed, Cancelled *time.Time
}

// Waiting reports a planned email nobody has taken yet.
func (t Times) Waiting() bool {
	return t.Scheduled != nil && t.Claimed == nil && t.ended() == nil
}

// Sending reports a claimed email that has not ended (stuck ones too).
func (t Times) Sending() bool {
	return t.Claimed != nil && t.ended() == nil
}

func (t Times) ended() *time.Time {
	switch {
	case t.Sent != nil:
		return t.Sent
	case t.Failed != nil:
		return t.Failed
	}
	return t.Cancelled
}

// Of is the send's state at now.
func Of(t Times, now time.Time) State {
	switch {
	case t.Sent != nil:
		return Sent
	case t.Failed != nil:
		return Failed
	case t.Cancelled != nil:
		return Cancelled
	case t.Claimed != nil:
		if now.Sub(*t.Claimed) > StuckAfter {
			return Unknown
		}
		return Sending
	}
	return Planned
}

// CleanKey is an idempotency key as given, trimmed: printable ASCII
// without spaces, at most MaxKey long. No key is fine ("", true).
func CleanKey(k string) (string, bool) {
	k = strings.TrimSpace(k)
	if len(k) > MaxKey {
		return "", false
	}
	for _, r := range k {
		if r <= ' ' || r > '~' {
			return "", false
		}
	}
	return k, true
}

// KeyFor is one action's key for one of the documents it sends (a bulk
// run): the same action and document always give the same key, within
// MaxKey. No action key gives none.
func KeyFor(action, documentID string) string {
	if action == "" {
		return ""
	}
	k := action + ":" + documentID
	if len(k) <= MaxKey {
		return k
	}
	sum := sha256.Sum256([]byte(k))
	return "h:" + hex.EncodeToString(sum[:])
}

// MaxFailReason is the most characters of a failed message's reason kept.
const MaxFailReason = 500

// credentialsInURL is the user and password part of an address
// (scheme://user:password@host).
var credentialsInURL = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s@]+@`)

// FailReason is err as kept with a failed email, for the shop to read:
// the mail server's (or the app's) words on one line, without any
// user:password in an address, and at most MaxFailReason characters.
// The mail client never puts its password in an error; this makes sure.
func FailReason(err error) string {
	if err == nil {
		return ""
	}
	text := credentialsInURL.ReplaceAllString(strings.Join(strings.Fields(err.Error()), " "), "${1}***@")
	if r := []rune(text); len(r) > MaxFailReason {
		text = string(r[:MaxFailReason-1]) + "…"
	}
	return text
}
