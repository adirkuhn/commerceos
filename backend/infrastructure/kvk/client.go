// Package kvk searches the Dutch business register through the KVK APIs
// (Zoeken, Basisprofiel and Vestigingsprofiel) with the shop's own API
// key. A request carries only the KVK number or name searched for.
package kvk

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/lookups"
)

// The KVK APIs, in production and KVK's test environment.
const (
	DefaultProductionURL = "https://api.kvk.nl/api"
	DefaultTestURL       = "https://api.kvk.nl/test/api"
)

const (
	pageSize    = 20
	maxResponse = 2 << 20
)

// Client calls the KVK APIs.
type Client struct {
	ProductionURL string
	TestURL       string
	HTTP          *http.Client
}

// New is a client for the real KVK APIs.
func New() *Client {
	return &Client{ProductionURL: DefaultProductionURL, TestURL: DefaultTestURL, HTTP: &http.Client{Timeout: 15 * time.Second}}
}

var _ lookups.KVK = (*Client)(nil)

func (c *Client) base(env lookups.KVKEnvironment) string {
	if env == lookups.KVKTest {
		return c.TestURL
	}
	return c.ProductionURL
}

// errNotFound is a 404; what it means depends on the call.
var errNotFound = fmt.Errorf("kvk: not found")

func (c *Client) get(ctx context.Context, a lookups.KVKAccess, path string, q url.Values, out any) error {
	u := c.base(a.Environment) + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("apikey", a.Key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "CommerceOS")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%w: request failed", lookups.ErrKVKUnavailable)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return fmt.Errorf("%w: reading the answer failed", lookups.ErrKVKUnavailable)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return lookups.ErrKVKKeyRejected
	case resp.StatusCode == http.StatusTooManyRequests:
		return lookups.ErrKVKRateLimited
	case resp.StatusCode == http.StatusNotFound:
		return errNotFound
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("%w: status %d", lookups.ErrKVKUnavailable, resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%w: unreadable answer", lookups.ErrKVKUnavailable)
	}
	return nil
}

type searchAnswer struct {
	Resultaten []struct {
		KVKNummer        string `json:"kvkNummer"`
		Vestigingsnummer string `json:"vestigingsnummer"`
		Naam             string `json:"naam"`
		Type             string `json:"type"`
		Adres            struct {
			Binnenlands struct {
				Straatnaam string `json:"straatnaam"`
				Plaats     string `json:"plaats"`
			} `json:"binnenlandsAdres"`
			Buitenlands struct {
				Straatnaam string `json:"straatHuisnummer"`
				Plaats     string `json:"postcodeWoonplaats"`
			} `json:"buitenlandsAdres"`
		} `json:"adres"`
	} `json:"resultaten"`
}

// Search finds businesses by KVK number or name; none found is an empty
// list.
func (c *Client) Search(ctx context.Context, a lookups.KVKAccess, q lookups.KVKQuery) ([]lookups.KVKResult, error) {
	params := url.Values{"pagina": {"1"}, "resultatenPerPagina": {strconv.Itoa(pageSize)}}
	if q.KVKNumber != "" {
		params.Set("kvkNummer", q.KVKNumber)
	} else {
		params.Set("naam", q.Name)
	}
	var ans searchAnswer
	if err := c.get(ctx, a, "/v2/zoeken", params, &ans); err != nil {
		if err == errNotFound {
			return nil, nil
		}
		return nil, err
	}
	out := make([]lookups.KVKResult, 0, len(ans.Resultaten))
	for _, r := range ans.Resultaten {
		street, city := r.Adres.Binnenlands.Straatnaam, r.Adres.Binnenlands.Plaats
		if street == "" && city == "" {
			street, city = r.Adres.Buitenlands.Straatnaam, r.Adres.Buitenlands.Plaats
		}
		out = append(out, lookups.KVKResult{
			KVKNumber: r.KVKNummer, EstablishmentNumber: r.Vestigingsnummer, Name: r.Naam,
			Street: street, City: city, Main: r.Type == "hoofdvestiging",
		})
	}
	return out, nil
}

type address struct {
	Type          string `json:"type"`
	Straatnaam    string `json:"straatnaam"`
	Huisnummer    int    `json:"huisnummer"`
	Huisletter    string `json:"huisletter"`
	Toevoeging    string `json:"huisnummerToevoeging"`
	Postcode      string `json:"postcode"`
	Plaats        string `json:"plaats"`
	Land          string `json:"land"`
	Postbusnummer int    `json:"postbusnummer"`
}

type establishment struct {
	Vestigingsnummer string    `json:"vestigingsnummer"`
	Adressen         []address `json:"adressen"`
}

type basisprofiel struct {
	KVKNummer    string `json:"kvkNummer"`
	Naam         string `json:"naam"`
	Handelsnamen []struct {
		Naam     string `json:"naam"`
		Volgorde int    `json:"volgorde"`
	} `json:"handelsnamen"`
	Embedded struct {
		Hoofdvestiging establishment `json:"hoofdvestiging"`
		Eigenaar       struct {
			Rechtsvorm            string `json:"rechtsvorm"`
			UitgebreideRechtsvorm string `json:"uitgebreideRechtsvorm"`
		} `json:"eigenaar"`
	} `json:"_embedded"`
}

// legalForms are the KVK legal forms written as Dutch invoices write them.
var legalForms = map[string]string{
	"BeslotenVennootschap":      "B.V.",
	"NaamlozeVennootschap":      "N.V.",
	"Eenmanszaak":               "Eenmanszaak",
	"VennootschapOnderFirma":    "V.O.F.",
	"CommanditaireVennootschap": "C.V.",
	"Maatschap":                 "Maatschap",
	"Stichting":                 "Stichting",
	"Vereniging":                "Vereniging",
	"Cooperatie":                "Coöperatie",
	"Coöperatie":                "Coöperatie",
}

// Profile is a business's details, with the address of its main
// establishment or, given one, of that establishment.
func (c *Client) Profile(ctx context.Context, a lookups.KVKAccess, kvkNumber, establishmentNumber string) (*lookups.KVKProfile, error) {
	var bp basisprofiel
	if err := c.get(ctx, a, "/v1/basisprofielen/"+url.PathEscape(kvkNumber), url.Values{"geoData": {"false"}}, &bp); err != nil {
		if err == errNotFound {
			return nil, lookups.ErrKVKNotFound
		}
		return nil, err
	}
	est := bp.Embedded.Hoofdvestiging
	if establishmentNumber != "" && establishmentNumber != est.Vestigingsnummer {
		var other establishment
		if err := c.get(ctx, a, "/v1/vestigingsprofielen/"+url.PathEscape(establishmentNumber), url.Values{"geoData": {"false"}}, &other); err != nil {
			if err == errNotFound {
				return nil, lookups.ErrKVKNotFound
			}
			return nil, err
		}
		est = other
	}
	sort.SliceStable(bp.Handelsnamen, func(i, j int) bool { return bp.Handelsnamen[i].Volgorde < bp.Handelsnamen[j].Volgorde })
	names := make([]string, 0, len(bp.Handelsnamen))
	for _, h := range bp.Handelsnamen {
		names = append(names, h.Naam)
	}
	form := legalForms[bp.Embedded.Eigenaar.Rechtsvorm]
	if form == "" {
		form = bp.Embedded.Eigenaar.UitgebreideRechtsvorm
	}
	return &lookups.KVKProfile{
		KVKNumber: bp.KVKNummer, EstablishmentNumber: est.Vestigingsnummer, Name: bp.Naam,
		TradeNames: names, LegalForm: form, Address: pickAddress(est.Adressen),
	}, nil
}

// pickAddress is the visiting address, else the first one.
func pickAddress(list []address) lookups.KVKAddress {
	if len(list) == 0 {
		return lookups.KVKAddress{}
	}
	pick := list[0]
	for _, a := range list {
		if a.Type == "bezoekadres" {
			pick = a
			break
		}
	}
	out := lookups.KVKAddress{
		Street: pick.Straatnaam, HouseLetter: pick.Huisletter, Addition: pick.Toevoeging,
		PostalCode: postcode(pick.Postcode), City: pick.Plaats,
	}
	if pick.Huisnummer > 0 {
		out.HouseNumber = strconv.Itoa(pick.Huisnummer)
	}
	if strings.EqualFold(pick.Land, "Nederland") || pick.Land == "" && pick.Postcode != "" {
		out.Country = "NL"
	}
	return out
}

// postcode writes a Dutch postcode as 1234 AB.
func postcode(s string) string {
	s = strings.ToUpper(strings.ReplaceAll(s, " ", ""))
	if len(s) == 6 {
		return s[:4] + " " + s[4:]
	}
	return s
}
