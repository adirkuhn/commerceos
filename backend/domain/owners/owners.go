// Package owners is who owns the shop's business and how its profit is
// theirs: the legal form, a partnership's partners (VOF, eenmanszaak)
// with their own equity accounts, and each financial year's profit split.
package owners

import (
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrLegalFormInvalid    = errs.New("OWNERS_LEGAL_FORM_INVALID", "the legal form is vof, eenmanszaak, bv or empty")
	ErrPartnerNotFound     = errs.New("OWNERS_PARTNER_NOT_FOUND", "partner not found")
	ErrPartnerNameRequired = errs.New("OWNERS_PARTNER_NAME_REQUIRED", "a partner needs a name")
	ErrPartnerDates        = errs.New("OWNERS_PARTNER_DATES", "a partner cannot leave before they joined")
	ErrTooManyPartners     = errs.New("OWNERS_TOO_MANY_PARTNERS", "the legal form allows no more partners")
	ErrNoPartners          = errs.New("OWNERS_NO_PARTNERS", "this legal form has no partners: its profit is not split")
)

// LegalForm is the business's legal form; NoLegalForm until the shop picks
// one.
type LegalForm string

const (
	NoLegalForm LegalForm = ""
	VOF         LegalForm = "vof"
	Eenmanszaak LegalForm = "eenmanszaak"
	BV          LegalForm = "bv"
)

func (f LegalForm) Valid() bool {
	switch f {
	case NoLegalForm, VOF, Eenmanszaak, BV:
		return true
	}
	return false
}

// SplitsProfit says whether the year's profit is the owners' own, split
// over the partners and taxed in their income tax: a VOF's partners, a
// sole trader. A BV keeps its profit.
func (f LegalForm) SplitsProfit() bool { return f.MaxPartners() > 0 }

// MaxPartners is how many partners the form has at most: the RGS has
// equity headings for five (BEivKap, BEivKa2 to BEivKa5).
func (f LegalForm) MaxPartners() int {
	switch f {
	case VOF:
		return maxPartners
	case Eenmanszaak:
		return 1
	}
	return 0
}

const maxPartners = 5

// AccountPlan is a partner's three equity accounts: their capital, and
// the private deposits and withdrawals closed into it at the year end.
type AccountPlan struct {
	Capital, Deposits, Withdrawals string
}

// Accounts are partner number's accounts in the chart (RGS heading and
// a default account number).
type Accounts int

func AccountsFor(number int) Accounts { return Accounts(number) }

// heading is the RGS equity heading of the partner: firmant 1 is the
// sole trader's BEivKap, firmant 2 to 5 BEivKa2 to BEivKa5.
func (n Accounts) heading() string {
	if n == 1 {
		return "BEivKap"
	}
	return fmt.Sprintf("BEivKa%d", int(n))
}

func (n Accounts) Taxonomy() AccountPlan {
	h := n.heading()
	return AccountPlan{Capital: h + "Ond", Deposits: h + "Prs", Withdrawals: h + "Pro"}
}

// Codes are the default account numbers: 05n0, 05n1, 05n2.
func (n Accounts) Codes() AccountPlan {
	return AccountPlan{Capital: fmt.Sprintf("05%d0", int(n)), Deposits: fmt.Sprintf("05%d1", int(n)), Withdrawals: fmt.Sprintf("05%d2", int(n))}
}

// Partner is one owner of a partnership, with their equity accounts.
type Partner struct {
	ID       string
	TenantID string
	// Number is the partner's place, 1 to 5: it picks their RGS heading.
	Number               int
	Name                 string
	JoinedOn, LeftOn     *time.Time
	CapitalAccountID     string
	DepositsAccountID    string
	WithdrawalsAccountID string
	ArchivedAt           *time.Time
}

// Draft is a new partner.
type Draft struct {
	Name     string
	JoinedOn *time.Time
}

// Change is an edit of a partner; nil fields stay.
type Change struct {
	Name             *string
	JoinedOn, LeftOn *time.Time
	// ClearJoinedOn / ClearLeftOn empty the date.
	ClearJoinedOn, ClearLeftOn bool
}

func NewPartner(d Draft, number int) (Partner, error) {
	if number < 1 || number > maxPartners {
		return Partner{}, ErrTooManyPartners
	}
	p := Partner{Number: number}
	return p.Apply(Change{Name: &d.Name, JoinedOn: d.JoinedOn})
}

func (p Partner) Apply(c Change) (Partner, error) {
	if c.Name != nil {
		name := strings.TrimSpace(*c.Name)
		if name == "" {
			return Partner{}, ErrPartnerNameRequired
		}
		p.Name = name
	}
	if c.ClearJoinedOn {
		p.JoinedOn = nil
	} else if c.JoinedOn != nil {
		p.JoinedOn = c.JoinedOn
	}
	if c.ClearLeftOn {
		p.LeftOn = nil
	} else if c.LeftOn != nil {
		p.LeftOn = c.LeftOn
	}
	if p.JoinedOn != nil && p.LeftOn != nil && p.LeftOn.Before(*p.JoinedOn) {
		return Partner{}, ErrPartnerDates
	}
	return p, nil
}

// ActiveIn says whether the partner was a partner on any day from from
// through to, and not archived.
func (p Partner) ActiveIn(from, to time.Time) bool {
	if p.ArchivedAt != nil {
		return false
	}
	if p.JoinedOn != nil && p.JoinedOn.After(to) {
		return false
	}
	return p.LeftOn == nil || !p.LeftOn.Before(from)
}
