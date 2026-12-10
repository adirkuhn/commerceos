// Package chartscheme holds the standard charts of accounts a shop can
// start its ledger accounts from, such as the Dutch Referentie
// Grootboekschema (RGS). The data is static and embedded; see data/README.md.
package chartscheme

import (
	"embed"
	"encoding/csv"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

//go:embed data/*.csv
var files embed.FS

// DutchRGS is the id of the Dutch standard chart.
const DutchRGS = "nl-rgs-3.8"

// Side is the statement a code belongs to.
type Side int

const (
	AnySide Side = iota
	BalanceSheet
	ProfitAndLoss
)

// Item is one code of a scheme. Level 1 is the statement, 2 a heading, 3 a
// section, 4 an account.
type Item struct {
	Code        string
	Reference   string
	Name        string
	Description string
	// DebitCredit is "D", "C" or empty for headings.
	DebitCredit string
	Level       int
	Parent      string
	// Basic marks the codes the scheme recommends for small businesses.
	Basic bool
	// Addition marks an account CommerceOS suggests where the scheme has
	// none (data/*-additions.csv): its code and number are ours, never
	// the scheme's.
	Addition bool
}

// Taxonomy is the scheme code the item reports under: its own, or for an
// addition the official section it sits in.
func (it Item) Taxonomy() string {
	if it.Addition {
		return it.Parent
	}
	return it.Code
}

// Side reports the statement of the code: RGS codes start with B for the
// balance sheet and W for profit and loss.
func (it Item) Side() Side {
	switch {
	case strings.HasPrefix(it.Code, "B"):
		return BalanceSheet
	case strings.HasPrefix(it.Code, "W"):
		return ProfitAndLoss
	}
	return AnySide
}

// Heading is a level-2 item with its basic sections.
type Heading struct {
	Item
	Sections []Item
}

// Scheme is a standard chart of accounts.
type Scheme struct {
	ID      string
	Country string
	Name    string
	Version string
	Source  string
	file    string
	// additions is the file of accounts suggested beside the scheme's.
	additions string

	once     sync.Once
	items    []Item
	byCode   map[string]int
	children map[string][]int
}

var schemes = []*Scheme{{
	ID: DutchRGS, Country: "NL", Name: "Referentie Grootboekschema (RGS)", Version: "3.8",
	Source: "https://www.referentiegrootboekschema.nl/definitieve-versie-rgs-38", file: "data/nl-rgs-3.8.csv",
	additions: "data/nl-rgs-3.8-additions.csv",
}}

// All returns every built-in scheme.
func All() []*Scheme { return slices.Clone(schemes) }

// Lookup returns the scheme with the given id.
func Lookup(id string) (*Scheme, bool) {
	for _, s := range schemes {
		if s.ID == id {
			return s, true
		}
	}
	return nil, false
}

// ForCountry returns the schemes meant for a country.
func ForCountry(country string) []*Scheme {
	var out []*Scheme
	for _, s := range schemes {
		if s.Country == country {
			out = append(out, s)
		}
	}
	return out
}

// Item returns the code's item.
func (s *Scheme) Item(code string) (Item, bool) {
	s.load()
	i, ok := s.byCode[code]
	if !ok {
		return Item{}, false
	}
	return s.items[i], true
}

// HeadingOf returns the level-2 heading a code falls under (a heading
// is its own); false for a statement or an unknown code.
func (s *Scheme) HeadingOf(code string) (Item, bool) {
	it, ok := s.Item(code)
	for ok && it.Level > 2 {
		it, ok = s.Item(it.Parent)
	}
	if !ok || it.Level != 2 {
		return Item{}, false
	}
	return it, true
}

// Headings returns the level-2 headings with their basic sections, in
// scheme order (balance sheet first).
func (s *Scheme) Headings() []Heading {
	s.load()
	var out []Heading
	for _, it := range s.items {
		if it.Level != 2 || !it.Basic {
			continue
		}
		h := Heading{Item: it}
		for _, i := range s.children[it.Code] {
			if c := s.items[i]; c.Level == 3 && c.Basic {
				h.Sections = append(h.Sections, c)
			}
		}
		if len(h.Sections) > 0 {
			out = append(out, h)
		}
	}
	return out
}

// Accounts returns the basic accounts (level 4) of a section.
func (s *Scheme) Accounts(section string) []Item {
	s.load()
	var out []Item
	for _, i := range s.children[section] {
		if c := s.items[i]; c.Level == 4 && c.Basic {
			out = append(out, c)
		}
	}
	return out
}

// Official returns the scheme's own items, without the additions.
func (s *Scheme) Official() []Item {
	s.load()
	var out []Item
	for _, it := range s.items {
		if !it.Addition {
			out = append(out, it)
		}
	}
	return out
}

// Additions returns the accounts suggested beside the scheme's own.
func (s *Scheme) Additions() []Item {
	s.load()
	var out []Item
	for _, it := range s.items {
		if it.Addition {
			out = append(out, it)
		}
	}
	return out
}

// load reads the embedded files once: the scheme, then its additions.
// Tests check the files, so a failure here is a build defect and panics.
func (s *Scheme) load() {
	s.once.Do(func() {
		items, err := read(s.file)
		if err != nil {
			panic(fmt.Sprintf("chartscheme %s: %v", s.ID, err))
		}
		if s.additions != "" {
			extra, err := read(s.additions)
			if err != nil {
				panic(fmt.Sprintf("chartscheme %s additions: %v", s.ID, err))
			}
			for i := range extra {
				extra[i].Addition = true
			}
			items = append(items, extra...)
		}
		s.items = items
		s.byCode = make(map[string]int, len(items))
		s.children = map[string][]int{}
		for i, it := range items {
			s.byCode[it.Code] = i
			s.children[it.Parent] = append(s.children[it.Parent], i)
		}
	})
}

func read(name string) ([]Item, error) {
	f, err := files.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(rows))
	for _, r := range rows[1:] {
		level, err := strconv.Atoi(r[5])
		if err != nil {
			return nil, fmt.Errorf("%s: level %q", r[0], r[5])
		}
		items = append(items, Item{
			Code: r[0], Reference: r[1], Name: r[2], Description: r[3], DebitCredit: r[4],
			Level: level, Parent: r[6], Basic: r[7] == "true",
		})
	}
	return items, nil
}
