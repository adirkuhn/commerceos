// Package revolutbusiness reads the accounts and transactions of a Revolut
// Business account through its Business API, with an API key the account
// holder creates in Revolut Business. A key made with a signing key needs
// every request signed (Ed25519, see do). It is not the Revolut merchant
// API in infrastructure/revolut, which takes card payments.
package revolutbusiness

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
)

// DefaultBaseURL is the Business API in production.
const DefaultBaseURL = "https://b2b.revolut.com/api/1.0"

const (
	maxPageSize = 1000
	maxPages    = 10000
	maxResponse = 50 << 20
)

// Errors returned by Client: why Revolut refused a request. Revolut's own
// message stays in the error's text, for the log only.
var (
	// ErrKeyRejected reports an API key Revolut does not accept (401):
	// wrong, revoked or past its expiry date.
	ErrKeyRejected = errors.New("revolut business: the API key was not accepted")
	// ErrPermission reports a key without the permission the request
	// needs (403).
	ErrPermission = errors.New("revolut business: the API key lacks a permission")
	// ErrSignature reports a request without the signature the key needs,
	// or one Revolut could not verify with the public key it has.
	ErrSignature = errors.New("revolut business: the request signature was refused")
	// ErrIPRejected reports a key limited to IP addresses the request did
	// not come from.
	ErrIPRejected = errors.New("revolut business: the request's IP address is not allowed")
	// ErrTimestamp reports a signed request whose time Revolut finds too
	// far from its own.
	ErrTimestamp = errors.New("revolut business: the request time was refused")
	// ErrRateLimited reports Revolut's limit on requests.
	ErrRateLimited = errors.New("revolut business: no more requests allowed for now")
	// ErrRefused reports a request Revolut found wrong (400, 404, 409,
	// 422): what was sent, not the key.
	ErrRefused = errors.New("revolut business: the request was refused")
)

// Client calls the Business API with an API key.
type Client struct {
	BaseURL string
	Key     string
	// SigningKey signs every request when set: a key made with a signing
	// key in Revolut's API Console is refused without.
	SigningKey ed25519.PrivateKey
	// Now is the clock signatures are dated by; time.Now when nil.
	Now  func() time.Time
	HTTP *http.Client
	// PageSize is the transactions asked per request; 1000, the most, when 0.
	PageSize int
}

// Account is an active account with its IBAN, if it has one.
type Account struct {
	ID, Name, Currency, IBAN string
}

// Accounts lists the active accounts with the IBAN they receive SEPA
// transfers on, or else any IBAN they have.
func (c *Client) Accounts(ctx context.Context) ([]Account, error) {
	var list []struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Currency string `json:"currency"`
		State    string `json:"state"`
	}
	if err := c.get(ctx, "/accounts", &list); err != nil {
		return nil, err
	}
	var out []Account
	for _, a := range list {
		if a.State != "active" {
			continue
		}
		var details []struct {
			IBAN    string   `json:"iban"`
			Schemes []string `json:"schemes"`
		}
		if err := c.get(ctx, "/accounts/"+url.PathEscape(a.ID)+"/bank-details", &details); err != nil {
			return nil, err
		}
		iban := ""
		for _, d := range details {
			if d.IBAN == "" {
				continue
			}
			sepa := slices.Contains(d.Schemes, "sepa")
			if iban == "" || sepa {
				iban = bank.NormalizeIBAN(d.IBAN)
			}
			if sepa {
				break
			}
		}
		out = append(out, Account{ID: a.ID, Name: strings.TrimSpace(a.Name), Currency: a.Currency, IBAN: iban})
	}
	return out, nil
}

type leg struct {
	AccountID    string      `json:"account_id"`
	Amount       json.Number `json:"amount"`
	Fee          json.Number `json:"fee"`
	Currency     string      `json:"currency"`
	BillAmount   json.Number `json:"bill_amount"`
	BillCurrency string      `json:"bill_currency"`
	Description  string      `json:"description"`
}

type transaction struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	State       string `json:"state"`
	CreatedAt   string `json:"created_at"`
	CompletedAt string `json:"completed_at"`
	Reference   string `json:"reference"`
	Merchant    *struct {
		Name string `json:"name"`
	} `json:"merchant"`
	Legs []leg `json:"legs"`
}

// Transactions returns the account's completed transactions created from
// the time on, oldest first. Revolut answers newest first, a page at a
// time; the next page ends where the last one did.
func (c *Client) Transactions(ctx context.Context, accountID string, from time.Time) ([]bankfeed.Transaction, error) {
	size := c.PageSize
	if size <= 0 || size > maxPageSize {
		size = maxPageSize
	}
	var txs []bankfeed.Transaction
	to := ""
	for page := 0; page < maxPages; page++ {
		q := url.Values{"account": {accountID}, "from": {from.UTC().Format(time.RFC3339)}, "count": {strconv.Itoa(size)}}
		if to != "" {
			q.Set("to", to)
		}
		var list []transaction
		if err := c.get(ctx, "/transactions?"+q.Encode(), &list); err != nil {
			return nil, err
		}
		for _, t := range list {
			if t.State != "completed" {
				continue
			}
			tx, ok, err := read(t, accountID)
			if err != nil {
				return nil, err
			}
			if ok {
				txs = append(txs, tx)
			}
		}
		if len(list) < size || list[len(list)-1].CreatedAt == to {
			break
		}
		to = list[len(list)-1].CreatedAt
	}
	slices.Reverse(txs)
	slices.SortStableFunc(txs, func(a, b bankfeed.Transaction) int { return a.BookingDate.Compare(b.BookingDate) })
	return txs, nil
}

func day(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, false
	}
	return bankfeed.DateOf(t.UTC()), true
}

func minor(n json.Number) (int64, error) {
	if n == "" {
		return 0, nil
	}
	return bankfeed.ParseAmount(n.String())
}

// counterparty takes the name out of the descriptions Revolut gives
// transfers, such as "To Hosting Company" or "Payment from Example B.V.".
func counterparty(description string) string {
	for _, prefix := range []string{"Payment from ", "Money added from ", "Transfer from ", "Transfer to ", "From ", "To "} {
		if rest, ok := strings.CutPrefix(description, prefix); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// read takes the account's leg of a transaction; an exchange has a leg on
// each of its accounts.
func read(t transaction, accountID string) (bankfeed.Transaction, bool, error) {
	i := slices.IndexFunc(t.Legs, func(l leg) bool { return l.AccountID == accountID })
	if i < 0 {
		return bankfeed.Transaction{}, false, nil
	}
	l := t.Legs[i]
	amount, err := minor(l.Amount)
	if err != nil {
		return bankfeed.Transaction{}, false, fmt.Errorf("revolut business: transaction %s: %w", t.ID, err)
	}
	fee, err := minor(l.Fee)
	if err != nil {
		return bankfeed.Transaction{}, false, fmt.Errorf("revolut business: transaction %s fee: %w", t.ID, err)
	}
	// What the transaction did to the balance: the fee is paid on top.
	if fee < 0 {
		fee = -fee
	}
	amount -= fee
	date, ok := day(t.CompletedAt)
	if !ok {
		if date, ok = day(t.CreatedAt); !ok {
			return bankfeed.Transaction{}, false, fmt.Errorf("revolut business: transaction %s without a date", t.ID)
		}
	}
	out := bankfeed.Transaction{ExternalID: t.ID, BookingDate: date, AmountMinor: amount, Currency: l.Currency, Code: strings.ToUpper(t.Type)}
	if created, ok := day(t.CreatedAt); ok {
		out.ValueDate = &created
	}
	description := strings.TrimSpace(l.Description)
	out.Description = firstOf(strings.TrimSpace(t.Reference), description)
	if t.Merchant != nil && strings.TrimSpace(t.Merchant.Name) != "" {
		out.CounterpartyName = strings.TrimSpace(t.Merchant.Name)
	} else {
		out.CounterpartyName = counterparty(description)
	}
	// A payment in another currency says what it was in that currency.
	if l.BillCurrency != "" && l.BillCurrency != l.Currency && l.BillAmount != "" {
		if billed, err := minor(l.BillAmount); err == nil {
			if billed < 0 {
				billed = -billed
			}
			out.Description += fmt.Sprintf(" %s %d.%02d", l.BillCurrency, billed/100, billed%100)
		}
	}
	out.Description = bankfeed.CompactSpaces(out.Description)
	return out, true, nil
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	return c.do(ctx, http.MethodGet, path, nil, out)
}

// signedMessage is what Revolut verifies a signature over: the timestamp,
// the upper-case method, the path from /api on, the query string as sent
// (without "?") and the minified JSON body, with nothing between them.
func signedMessage(timestamp, method, path, query string, body []byte) string {
	return timestamp + strings.ToUpper(method) + path + query + string(body)
}

// minified is body as minified JSON, sent and signed as is.
func minified(body any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(body); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// do sends a request with body (nil: none) as JSON, signed when the client
// has a signing key, and reads the answer into out (nil: ignored).
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	var payload []byte
	if body != nil {
		var err error
		if payload, err = minified(body); err != nil {
			return fmt.Errorf("revolut business: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.SigningKey != nil {
		now := time.Now
		if c.Now != nil {
			now = c.Now
		}
		ts := strconv.FormatInt(now().UnixMilli(), 10)
		msg := signedMessage(ts, method, req.URL.EscapedPath(), req.URL.RawQuery, payload)
		req.Header.Set("Revolut-Api-Timestamp", ts)
		req.Header.Set("Revolut-Api-Signature", base64.StdEncoding.EncodeToString(ed25519.Sign(c.SigningKey, []byte(msg))))
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("revolut business: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return fmt.Errorf("revolut business: %w", err)
	}
	if resp.StatusCode >= 300 {
		return classify(resp.StatusCode, raw)
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("revolut business: read answer: %w", err)
	}
	return nil
}

// ipWords find a refusal for the IP address the request came from.
var ipWords = regexp.MustCompile(`\bip\b|allowlist|whitelist`)

// classify says why Revolut refused a request. Its message picks the case
// where the status alone does not tell (a signature, the time or the IP
// address can be refused with 400, 401 or 403); it is kept in the error's
// text for the log, cut short, and never shown.
func classify(status int, raw []byte) error {
	var p struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
		ErrorID string `json:"error_id"`
	}
	_ = json.Unmarshal(raw, &p) // a body that is not JSON leaves only the status
	msg := strings.TrimSpace(p.Message)
	if r := []rune(msg); len(r) > 200 {
		msg = string(r[:200])
	}
	detail := fmt.Sprintf("%s (%d", firstOf(msg, http.StatusText(status)), status)
	if p.Code != nil {
		detail += fmt.Sprintf(", code %v", p.Code)
	}
	if p.ErrorID != "" {
		detail += ", error_id " + p.ErrorID
	}
	detail += ")"
	lower := strings.ToLower(msg)
	var kind error
	switch {
	case status == http.StatusTooManyRequests:
		kind = ErrRateLimited
	case status < 400 || status >= 500:
		return fmt.Errorf("revolut business: %s", detail)
	case strings.Contains(lower, "signature"):
		kind = ErrSignature
	case strings.Contains(lower, "timestamp"):
		kind = ErrTimestamp
	case ipWords.MatchString(lower):
		kind = ErrIPRejected
	case status == http.StatusUnauthorized:
		kind = ErrKeyRejected
	case status == http.StatusForbidden:
		kind = ErrPermission
	case status == http.StatusBadRequest, status == http.StatusNotFound, status == http.StatusConflict, status == http.StatusUnprocessableEntity:
		kind = ErrRefused
	default:
		return fmt.Errorf("revolut business: %s", detail)
	}
	return fmt.Errorf("%w: %s", kind, detail)
}
