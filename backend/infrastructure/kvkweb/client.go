// Package kvkweb searches the Dutch business register through the public
// search of the KVK website. It is experimental and unofficial: the
// endpoint is not documented, needs no key and may change or block
// requests at any time; the official KVK API (package kvk) is the
// supported way. A request carries only the KVK number or name searched
// for, and a User-Agent that names no installation or user.
package kvkweb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/lookups"
)

const (
	// DefaultSearchURL is the search endpoint behind the KVK website.
	DefaultSearchURL = "https://web-api.kvk.nl/zoeken/v3/search"
	// DefaultConfigURL is the website's configuration, which holds the
	// profile id the search asks for.
	DefaultConfigURL = "https://www.kvk.nl/config.env.js"
)

const (
	// userAgent is an ordinary browser's: it names neither this software's
	// installation nor its users.
	userAgent      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/157.0.0.0 Safari/537.36"
	defaultTimeout = 5 * time.Second
	maxResponse    = 1 << 20
	resultsPerPage = "10"
	profileTTL     = 30 * time.Minute
)

// Client calls the KVK website search.
type Client struct {
	SearchURL string
	ConfigURL string
	HTTP      *http.Client
	// Timeout bounds a whole search, the profile id fetch included.
	Timeout time.Duration
	Now     func() time.Time

	mu            sync.Mutex
	profileID     string
	profileExpiry time.Time
}

// New is a client for the real KVK website.
func New() *Client {
	return &Client{SearchURL: DefaultSearchURL, ConfigURL: DefaultConfigURL, HTTP: &http.Client{Timeout: defaultTimeout},
		Timeout: defaultTimeout, Now: time.Now}
}

var (
	sharedOnce sync.Once
	shared     *Client
)

// Shared is the process's one client for the real KVK website, so every
// use case shares its profile id instead of fetching its own.
func Shared() *Client {
	sharedOnce.Do(func() { shared = New() })
	return shared
}

var _ lookups.KVKWebsite = (*Client)(nil)

type location struct {
	Street      string     `json:"straat"`
	HouseNumber flexString `json:"huisnummer"`
	Addition    string     `json:"huisnummerToevoeging"`
	PostalCode  string     `json:"postcode"`
	City        string     `json:"plaats"`
}

type item struct {
	KVKNumber     string    `json:"kvkNummer"`
	Establishment string    `json:"vestigingsnummer"`
	Name          string    `json:"naam"`
	Branch        bool      `json:"vestiging"`
	Kind          string    `json:"inschrijvingstype"`
	Visiting      *location `json:"bezoeklocatie"`
}

func (it item) main() bool { return it.Branch && it.Kind == "Hoofdvestiging" }

type searchAnswer struct {
	Data *struct {
		Items []item `json:"items"`
	} `json:"data"`
}

// Search finds businesses by KVK number or name, one result per business
// or establishment as the website lists them; none found is an empty list.
func (c *Client) Search(ctx context.Context, q lookups.KVKQuery) ([]lookups.KVKResult, error) {
	term := q.Name
	if q.KVKNumber != "" {
		term = q.KVKNumber
	}
	items, err := c.search(ctx, term)
	if err != nil {
		return nil, err
	}
	out := make([]lookups.KVKResult, 0, len(items))
	for _, it := range items {
		if it.KVKNumber == "" {
			continue
		}
		r := lookups.KVKResult{KVKNumber: it.KVKNumber, EstablishmentNumber: strings.TrimSpace(it.Establishment),
			Name: strings.TrimSpace(it.Name), Main: it.main()}
		if loc := it.Visiting; loc != nil {
			r.Street = strings.TrimSpace(loc.Street)
			r.City = strings.TrimSpace(loc.City)
		}
		out = append(out, r)
	}
	return out, nil
}

// Profile searches for the KVK number and takes the establishment asked
// for, else the main establishment, else any entry of the business. The
// website shows no trade names or legal form.
func (c *Client) Profile(ctx context.Context, kvkNumber, establishment string) (*lookups.KVKProfile, error) {
	items, err := c.search(ctx, kvkNumber)
	if err != nil {
		return nil, err
	}
	var pick *item
	for i := range items {
		it := &items[i]
		if it.KVKNumber != kvkNumber {
			continue
		}
		if establishment != "" {
			if strings.TrimSpace(it.Establishment) == establishment {
				pick = it
				break
			}
			continue
		}
		if pick == nil || rank(*it) > rank(*pick) {
			pick = it
		}
	}
	if pick == nil {
		return nil, lookups.ErrKVKNotFound
	}
	p := &lookups.KVKProfile{KVKNumber: pick.KVKNumber, EstablishmentNumber: strings.TrimSpace(pick.Establishment),
		Name: strings.TrimSpace(pick.Name), TradeNames: []string{}}
	if loc := pick.Visiting; loc != nil {
		p.Address = address(*loc)
	}
	return p, nil
}

// rank prefers the main establishment, which has the visiting address,
// to other establishments and to the legal entity, which has none.
func rank(it item) int {
	switch {
	case it.main():
		return 2
	case it.Branch:
		return 1
	default:
		return 0
	}
}

// address splits a single-letter addition off as the house letter (1A)
// and keeps longer ones as the addition (12-bis).
func address(loc location) lookups.KVKAddress {
	a := lookups.KVKAddress{
		Street: strings.TrimSpace(loc.Street), HouseNumber: strings.TrimSpace(string(loc.HouseNumber)),
		PostalCode: postcode(loc.PostalCode), City: strings.TrimSpace(loc.City),
	}
	if add := strings.TrimSpace(loc.Addition); utf8.RuneCountInString(add) == 1 {
		a.HouseLetter = add
	} else {
		a.Addition = add
	}
	if a.Street != "" || a.PostalCode != "" || a.City != "" {
		// The website's visiting locations are Dutch.
		a.Country = "NL"
	}
	return a
}

// postcode writes a Dutch postcode as 1234 AB.
func postcode(s string) string {
	s = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
	if len(s) == 6 {
		return s[:4] + " " + s[4:]
	}
	return s
}

func (c *Client) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return defaultTimeout
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) search(ctx context.Context, term string) ([]item, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	profileID, err := c.profile(ctx)
	if err != nil {
		return nil, err
	}
	params := url.Values{
		"q": {term}, "language": {"nl"}, "site": {"handelsregister"}, "size": {resultsPerPage}, "start": {"0"},
		"inschrijvingsstatus": {"ingeschreven"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.SearchURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Profileid", profileID)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: request failed", lookups.ErrKVKUnavailable)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return nil, fmt.Errorf("%w: reading the answer failed", lookups.ErrKVKUnavailable)
	}
	isJSON := looksJSON(resp.Header.Get("Content-Type"), body)
	switch {
	case !isJSON && isChallenge(body):
		// Bot protection answers with a challenge page, sometimes as a 5xx.
		return nil, fmt.Errorf("%w: challenge page (status %d)", lookups.ErrKVKBlocked, resp.StatusCode)
	case resp.StatusCode >= http.StatusInternalServerError:
		return nil, fmt.Errorf("%w: status %d", lookups.ErrKVKUnavailable, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		if resp.StatusCode == http.StatusBadRequest {
			// Most likely a profile id the website no longer accepts:
			// fetch it again next time.
			c.forgetProfile()
		}
		// 403 and 429 are refusals; any other answer means the search no
		// longer works the way it did, which is as good as blocked.
		return nil, fmt.Errorf("%w: status %d", lookups.ErrKVKBlocked, resp.StatusCode)
	case !isJSON:
		return nil, fmt.Errorf("%w: a page instead of results", lookups.ErrKVKBlocked)
	}
	var ans searchAnswer
	if err := json.Unmarshal(body, &ans); err != nil || ans.Data == nil {
		return nil, fmt.Errorf("%w: unexpected answer", lookups.ErrKVKBlocked)
	}
	return ans.Data.Items, nil
}

// profile is the website's search profile id, fetched from its
// configuration and kept for 30 minutes.
func (c *Client) profile(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if c.profileID != "" && now.Before(c.profileExpiry) {
		return c.profileID, nil
	}
	id, err := c.fetchProfile(ctx)
	if err != nil {
		return "", err
	}
	c.profileID, c.profileExpiry = id, now.Add(profileTTL)
	return id, nil
}

func (c *Client) forgetProfile() {
	c.mu.Lock()
	c.profileID, c.profileExpiry = "", time.Time{}
	c.mu.Unlock()
}

func (c *Client) fetchProfile(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.ConfigURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: configuration request failed", lookups.ErrKVKUnavailable)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode >= http.StatusInternalServerError:
		return "", fmt.Errorf("%w: configuration status %d", lookups.ErrKVKUnavailable, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return "", fmt.Errorf("%w: configuration status %d", lookups.ErrKVKBlocked, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return "", fmt.Errorf("%w: reading the configuration failed", lookups.ErrKVKUnavailable)
	}
	id, err := profileID(body)
	if err != nil {
		return "", fmt.Errorf("%w: %w", lookups.ErrKVKBlocked, err)
	}
	return id, nil
}

type envConfig struct {
	ProfileID string `json:"NEXT_PUBLIC_SEARCH_V2_GENERAL_SEARCH_PROFILE_ID"`
}

// profileID reads the profile id from the configuration script, which
// assigns one JSON object.
func profileID(body []byte) (string, error) {
	start, end := bytes.IndexByte(body, '{'), bytes.LastIndexByte(body, '}')
	if start == -1 || end <= start {
		return "", errors.New("no configuration object")
	}
	var cfg envConfig
	if err := json.Unmarshal(body[start:end+1], &cfg); err != nil {
		return "", errors.New("unreadable configuration")
	}
	if cfg.ProfileID == "" {
		return "", errors.New("no profile id in the configuration")
	}
	return cfg.ProfileID, nil
}

// looksJSON tells results from the HTML of a block or challenge page.
func looksJSON(contentType string, body []byte) bool {
	if mediaType, _, err := mime.ParseMediaType(contentType); err == nil && mediaType != "application/json" {
		return false
	}
	return bytes.HasPrefix(bytes.TrimSpace(body), []byte("{"))
}

// challengeMarks are what bot-protection pages say, whatever their status.
var challengeMarks = []string{"just a moment", "attention required", "challenge-platform", "captcha", "cf-chl"}

func isChallenge(body []byte) bool {
	page := strings.ToLower(string(body))
	for _, mark := range challengeMarks {
		if strings.Contains(page, mark) {
			return true
		}
	}
	return false
}

// flexString reads a value the website writes as a string or a number.
type flexString string

func (f *flexString) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		*f = flexString(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(raw, &n); err != nil {
		return errors.New("house number is neither a string nor a number")
	}
	*f = flexString(n.String())
	return nil
}
