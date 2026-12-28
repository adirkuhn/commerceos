// Package owners holds the use cases of who owns the business: its legal
// form, a partnership's partners with their equity accounts, and each
// financial year's profit split, booked when the year is closed.
package owners

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Store keeps the legal form, the partners and the profit splits, scoped
// to the tenant in ctx.
type Store interface {
	LegalForm(ctx context.Context) (owners.LegalForm, error)
	SetLegalForm(ctx context.Context, f owners.LegalForm) error
	// Partners lists every partner, archived ones too, by number.
	Partners(ctx context.Context) ([]owners.Partner, error)
	// Partner is owners.ErrPartnerNotFound when there is none.
	Partner(ctx context.Context, id string) (owners.Partner, error)
	CreatePartner(ctx context.Context, p *owners.Partner) error
	UpdatePartner(ctx context.Context, p owners.Partner) error
	// Split is the year's split; no shares when none was set.
	Split(ctx context.Context, yearID string) (owners.Split, error)
	SetSplit(ctx context.Context, s owners.Split) error
}

// Chart is the chart of accounts, to find or add the partners' accounts.
type Chart interface {
	List(ctx context.Context) ([]ledger.Account, error)
	CreateAll(ctx context.Context, accounts []ledger.Account) error
}

// Years are the financial years and their result.
type Years interface {
	Years(ctx context.Context) ([]periods.Year, error)
	// ProfitAndLoss is each profit-and-loss account's balance from from
	// through to (debit positive).
	ProfitAndLoss(ctx context.Context, from, to time.Time) ([]periods.AccountBalance, error)
}

// Balances are the accounts' balances on days (every line up to and
// including each day).
type Balances interface {
	BalancesOn(ctx context.Context, dates []time.Time) ([][]journal.Balance, error)
}

type Deps struct {
	DB       *gorm.DB
	Store    Store
	Chart    Chart
	Years    Years
	Balances Balances
	Outbox   eventrecord.Enqueuer
	Now      func() time.Time
}

type Service struct{ d Deps }

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{d: d}
}

func (s *Service) run(ctx context.Context, op string, fn func(ctx context.Context) error) error {
	if err := tenant.WithTenant(ctx, s.d.DB, fn); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// LegalForm is the business's legal form.
func (s *Service) LegalForm(ctx context.Context) (owners.LegalForm, error) {
	var out owners.LegalForm
	err := s.run(ctx, "legalForm", func(ctx context.Context) (err error) {
		out, err = s.d.Store.LegalForm(ctx)
		return err
	})
	return out, err
}

// SetLegalForm changes the legal form.
func (s *Service) SetLegalForm(ctx context.Context, f owners.LegalForm) error {
	if !f.Valid() {
		return owners.ErrLegalFormInvalid
	}
	return s.run(ctx, "setLegalForm", func(ctx context.Context) error {
		was, err := s.d.Store.LegalForm(ctx)
		if err != nil {
			return err
		}
		if was == f {
			return nil
		}
		if err := s.d.Store.SetLegalForm(ctx, f); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.LegalFormChanged, tenant.IDFromContext(ctx),
			eventrecord.Data{"legal_form": string(f), "previous": string(was)})
	})
}

// Partners lists the partners, archived ones too.
func (s *Service) Partners(ctx context.Context) ([]owners.Partner, error) {
	var out []owners.Partner
	err := s.run(ctx, "listPartners", func(ctx context.Context) (err error) {
		out, err = s.d.Store.Partners(ctx)
		return err
	})
	return out, err
}

func (s *Service) Partner(ctx context.Context, id string) (owners.Partner, error) {
	var out owners.Partner
	err := s.run(ctx, "getPartner", func(ctx context.Context) (err error) {
		out, err = s.d.Store.Partner(ctx, id)
		return err
	})
	return out, err
}

// CreatePartner adds a partner with the lowest free number, and their
// accounts: the chart's accounts of the partner's RGS heading when it has
// them (an imported chart), else new ones.
func (s *Service) CreatePartner(ctx context.Context, d owners.Draft) (owners.Partner, error) {
	var out owners.Partner
	err := s.run(ctx, "createPartner", func(ctx context.Context) error {
		form, err := s.d.Store.LegalForm(ctx)
		if err != nil {
			return err
		}
		if !form.SplitsProfit() {
			return owners.ErrNoPartners
		}
		all, err := s.d.Store.Partners(ctx)
		if err != nil {
			return err
		}
		if active(all) >= form.MaxPartners() {
			return owners.ErrTooManyPartners
		}
		p, err := owners.NewPartner(d, freeNumber(all))
		if err != nil {
			return err
		}
		created, err := s.accounts(ctx, &p, all)
		if err != nil {
			return err
		}
		if err := s.d.Store.CreatePartner(ctx, &p); err != nil {
			return err
		}
		out = p
		return eventrecord.Record(ctx, s.d.Outbox, events.PartnerCreated, p.ID,
			eventrecord.Data{"number": p.Number, "accounts_created": created})
	})
	return out, err
}

func active(all []owners.Partner) int {
	n := 0
	for _, p := range all {
		if p.ArchivedAt == nil {
			n++
		}
	}
	return n
}

// freeNumber is the lowest number no partner has, archived ones included
// (their accounts stay theirs).
func freeNumber(all []owners.Partner) int {
	for n := 1; ; n++ {
		if !slices.ContainsFunc(all, func(p owners.Partner) bool { return p.Number == n }) {
			return n
		}
	}
}

// accounts sets p's three accounts, adding the ones the chart lacks; how
// many it added.
func (s *Service) accounts(ctx context.Context, p *owners.Partner, all []owners.Partner) (int, error) {
	chart, err := s.d.Chart.List(ctx)
	if err != nil {
		return 0, err
	}
	if len(chart) == 0 {
		return 0, ledger.ErrNotSetUp
	}
	used := map[string]bool{}
	for _, o := range all {
		used[o.CapitalAccountID], used[o.DepositsAccountID], used[o.WithdrawalsAccountID] = true, true, true
	}
	plan := owners.AccountsFor(p.Number)
	tax, codes := plan.Taxonomy(), plan.Codes()
	wanted := []struct {
		taxonomy, code, name string
		into                 *string
	}{
		{tax.Capital, codes.Capital, "Kapitaal " + p.Name, &p.CapitalAccountID},
		{tax.Deposits, codes.Deposits, "Privéstortingen " + p.Name, &p.DepositsAccountID},
		{tax.Withdrawals, codes.Withdrawals, "Privéopnamen " + p.Name, &p.WithdrawalsAccountID},
	}
	var add []ledger.Account
	position := ledger.NextPosition(chart)
	for _, w := range wanted {
		if a := byTaxonomy(chart, w.taxonomy, used); a != nil {
			*w.into = a.ID
			continue
		}
		a, err := ledger.NewAccount(tenant.IDFromContext(ctx), ledger.Draft{Code: freeCode(chart, add, w.code), Name: w.name, Type: ledger.Equity}, position)
		if err != nil {
			return 0, err
		}
		a.Taxonomy = w.taxonomy
		position++
		add = append(add, a)
	}
	if len(add) == 0 {
		return 0, nil
	}
	if err := s.d.Chart.CreateAll(ctx, add); err != nil {
		return 0, err
	}
	i := 0
	for _, w := range wanted {
		if *w.into == "" {
			*w.into = add[i].ID
			if err := eventrecord.Record(ctx, s.d.Outbox, events.LedgerAccountCreated, add[i].ID,
				eventrecord.Data{"code": add[i].Code, "type": string(add[i].Type)}); err != nil {
				return 0, err
			}
			i++
		}
	}
	return len(add), nil
}

func byTaxonomy(chart []ledger.Account, taxonomy string, used map[string]bool) *ledger.Account {
	for _, a := range chart {
		if strings.EqualFold(a.Taxonomy, taxonomy) && !a.Archived() && !used[a.ID] {
			out := a
			return &out
		}
	}
	return nil
}

// freeCode is code, or code with a letter added when the chart has it.
func freeCode(chart, add []ledger.Account, code string) string {
	taken := func(c string) bool {
		return slices.ContainsFunc(chart, func(a ledger.Account) bool { return a.Code == c }) ||
			slices.ContainsFunc(add, func(a ledger.Account) bool { return a.Code == c })
	}
	out := code
	for l := 'a'; taken(out); l++ {
		out = code + string(l)
	}
	return out
}

// UpdatePartner changes a partner's name or dates.
func (s *Service) UpdatePartner(ctx context.Context, id string, c owners.Change) (owners.Partner, error) {
	var out owners.Partner
	err := s.run(ctx, "updatePartner", func(ctx context.Context) error {
		before, err := s.d.Store.Partner(ctx, id)
		if err != nil {
			return err
		}
		after, err := before.Apply(c)
		if err != nil {
			return err
		}
		if err := s.d.Store.UpdatePartner(ctx, after); err != nil {
			return err
		}
		out = after
		changes := eventrecord.NewChanges().Set("name", before.Name, after.Name).
			Set("joined_on", day(before.JoinedOn), day(after.JoinedOn)).Set("left_on", day(before.LeftOn), day(after.LeftOn))
		return eventrecord.Record(ctx, s.d.Outbox, events.PartnerUpdated, id, changes)
	})
	return out, err
}

func day(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(time.DateOnly)
}

// ArchivePartner keeps a partner with their accounts and past years, out
// of new splits.
func (s *Service) ArchivePartner(ctx context.Context, id string) (owners.Partner, error) {
	var out owners.Partner
	err := s.run(ctx, "archivePartner", func(ctx context.Context) error {
		p, err := s.d.Store.Partner(ctx, id)
		if err != nil {
			return err
		}
		if p.ArchivedAt != nil {
			out = p
			return nil
		}
		at := s.d.Now()
		p.ArchivedAt = &at
		if err := s.d.Store.UpdatePartner(ctx, p); err != nil {
			return err
		}
		out = p
		return eventrecord.Record(ctx, s.d.Outbox, events.PartnerArchived, id)
	})
	return out, err
}
