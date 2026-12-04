// Package stockbooks runs a shop keeping its stock value in the books:
// switching it on (with the accounts it needs) and off, posting the stock
// on hand when it starts, and the stock valuation.
package stockbooks

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/posting"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/stockbooks"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Store keeps the setting and reads stock (repositories.StockBooksRepo).
// Every call runs in the caller's tenant transaction.
type Store interface {
	// From is the day the shop keeps stock in the books from; nil when it
	// does not.
	From(ctx context.Context) (*time.Time, error)
	SetFrom(ctx context.Context, from *time.Time) error
	// AssignRoles gives each account its role, taking it off any account
	// that held it.
	AssignRoles(ctx context.Context, roles map[ledger.Role]string) error
	// OnHand is each SKU's stock at the end of asOf, at its cost price that
	// day.
	OnHand(ctx context.Context, asOf time.Time) ([]stockbooks.Row, error)
	// Balance is an account's balance at the end of asOf.
	Balance(ctx context.Context, accountID string, asOf time.Time) (int64, error)
}

// Chart reads and adds ledger accounts (ledger.Repository).
type Chart interface {
	List(ctx context.Context) ([]ledger.Account, error)
	CreateAll(ctx context.Context, accounts []ledger.Account) error
}

// Poster posts journal entries (application/journal.Poster).
type Poster interface {
	Post(ctx context.Context, d journal.Draft) (*journal.Entry, error)
	Lock(ctx context.Context) (periods.Lock, error)
}

// Deps are what the service needs.
type Deps struct {
	DB       *gorm.DB
	Store    Store
	Chart    Chart
	Setups   ledger.SetupRepository
	Settings settingsDomain.Repository
	Poster   Poster
	Outbox   eventrecord.Enqueuer
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// Account is a ledger account as the settings show it.
type Account struct {
	ID, Code, Name string
}

// Settings is whether and from when the shop keeps stock in the books,
// and the account of each stock role ("" ID when the chart has none).
type Settings struct {
	// Ledger is false until the chart of accounts is set up.
	Ledger   bool
	From     *time.Time
	Accounts map[ledger.Role]Account
}

func (s *Service) Get(ctx context.Context) (Settings, error) {
	var out Settings
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		out, err = s.settings(ctx)
		return err
	})
	return out, err
}

func (s *Service) settings(ctx context.Context) (Settings, error) {
	out := Settings{Accounts: map[ledger.Role]Account{}}
	setup, err := s.d.Setups.Get(ctx)
	if err != nil || setup == nil {
		return out, err
	}
	out.Ledger = true
	if out.From, err = s.d.Store.From(ctx); err != nil {
		return out, err
	}
	chart, err := s.d.Chart.List(ctx)
	if err != nil {
		return out, err
	}
	for _, a := range chart {
		if ledger.IsStockRole(a.Role) {
			out.Accounts[a.Role] = Account{ID: a.ID, Code: a.Code, Name: a.Name}
		}
	}
	return out, nil
}

// Enable keeps stock in the books from from on: the chart gets the
// accounts it lacks (picks names existing ones per role), and the stock
// days are posted in the background.
func (s *Service) Enable(ctx context.Context, from time.Time, picks map[ledger.Role]string) (Settings, error) {
	from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	var out Settings
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		setup, err := s.d.Setups.Get(ctx)
		if err != nil {
			return err
		}
		if setup == nil {
			return ledger.ErrNotSetUp
		}
		lock, err := s.d.Poster.Lock(ctx)
		if err != nil {
			return err
		}
		if lock.Locked(from) {
			return stockbooks.ErrFromLocked
		}
		shop, err := s.d.Settings.Get(ctx)
		if err != nil {
			return err
		}
		chart, err := s.d.Chart.List(ctx)
		if err != nil {
			return err
		}
		plan, err := ledger.PlanStockAccounts(chart, picks, setup.Scheme, string(shop.Language))
		if err != nil {
			return err
		}
		if len(plan.Assign) > 0 {
			if err := s.d.Store.AssignRoles(ctx, plan.Assign); err != nil {
				return err
			}
		}
		if len(plan.Create) > 0 {
			for i := range plan.Create {
				plan.Create[i].TenantID = tenant.IDFromContext(ctx)
				plan.Create[i].Position = len(chart) + i
			}
			if err := s.d.Chart.CreateAll(ctx, plan.Create); err != nil {
				return err
			}
		}
		if err := s.d.Store.SetFrom(ctx, &from); err != nil {
			return err
		}
		if err := s.changed(ctx, true, &from, len(plan.Create)); err != nil {
			return err
		}
		out, err = s.settings(ctx)
		return err
	})
	return out, err
}

// Disable stops keeping stock in the books; the stock days posted are
// reversed in the background.
func (s *Service) Disable(ctx context.Context) (Settings, error) {
	var out Settings
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		if err := s.d.Store.SetFrom(ctx, nil); err != nil {
			return err
		}
		if err := s.changed(ctx, false, nil, 0); err != nil {
			return err
		}
		var err error
		out, err = s.settings(ctx)
		return err
	})
	return out, err
}

func (s *Service) changed(ctx context.Context, enabled bool, from *time.Time, created int) error {
	data := eventrecord.Data{"enabled": enabled, "accounts_created": created}
	if from != nil {
		data["from"] = from.Format("2006-01-02")
	}
	id := tenant.IDFromContext(ctx)
	if err := eventrecord.Record(ctx, s.d.Outbox, events.StockBooksChanged, id, data); err != nil {
		return err
	}
	// The posting catch-up's consumer posts (or reverses) the stock days.
	return eventrecord.Record(ctx, s.d.Outbox, events.PostingCatchUpRequested, id, eventrecord.Data{})
}

// Opening is the stock on hand when the shop starts keeping stock in the
// books: the end of the day before the start, valued at cost.
func (s *Service) Opening(ctx context.Context) (stockbooks.Valuation, error) {
	var out stockbooks.Valuation
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		from, err := s.d.Store.From(ctx)
		if err != nil {
			return err
		}
		if from == nil {
			return stockbooks.ErrNotOn
		}
		asOf := from.AddDate(0, 0, -1)
		rows, err := s.d.Store.OnHand(ctx, asOf)
		if err != nil {
			return err
		}
		out = stockbooks.Value(asOf, rows, nil)
		return nil
	})
	return out, err
}

// PostOpening posts the stock on hand at the start, on the start date:
// the stock account against counter (usually equity or the opening
// balance's counter account).
func (s *Service) PostOpening(ctx context.Context, counter string) (*journal.Entry, error) {
	v, err := s.Opening(ctx)
	if err != nil {
		return nil, err
	}
	if v.Total == 0 {
		return nil, stockbooks.ErrOpeningNothing
	}
	var entry *journal.Entry
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		set, err := s.settings(ctx)
		if err != nil {
			return err
		}
		stock := set.Accounts[ledger.RoleStock].ID
		if stock == "" {
			return posting.ErrRoleMissing
		}
		if counter == "" || counter == stock {
			return stockbooks.ErrOpeningCounterAccount
		}
		shop, err := s.d.Settings.Get(ctx)
		if err != nil {
			return err
		}
		entry, err = s.d.Poster.Post(ctx, journal.Draft{Kind: journal.KindManual, Date: *set.From,
			Description: openingText(string(shop.Language)), Lines: []journal.Line{
				{AccountID: stock, AmountMinor: v.Total},
				{AccountID: counter, AmountMinor: -v.Total},
			}})
		if err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.StockOpeningPosted, entry.ID, eventrecord.Data{
			"date": set.From.Format("2006-01-02"), "value_minor_units": v.Total, "skus": len(v.Rows) - v.Unvalued})
	})
	if err != nil {
		return nil, fmt.Errorf("postStockOpening: %w", err)
	}
	return entry, nil
}

func openingText(language string) string {
	switch language {
	case "nl":
		return "Beginvoorraad"
	case "pt-BR":
		return "Estoque inicial"
	}
	return "Opening stock"
}

// Valuation is the stock on hand at the end of asOf against the stock
// account, when the shop keeps stock in the books.
func (s *Service) Valuation(ctx context.Context, asOf time.Time) (stockbooks.Valuation, error) {
	asOf = time.Date(asOf.Year(), asOf.Month(), asOf.Day(), 0, 0, 0, 0, time.UTC)
	var out stockbooks.Valuation
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		rows, err := s.d.Store.OnHand(ctx, asOf)
		if err != nil {
			return err
		}
		set, err := s.settings(ctx)
		if err != nil {
			return err
		}
		var booked *int64
		if stock := set.Accounts[ledger.RoleStock].ID; set.From != nil && stock != "" {
			b, err := s.d.Store.Balance(ctx, stock, asOf)
			if err != nil {
				return err
			}
			booked = &b
		}
		out = stockbooks.Value(asOf, rows, booked)
		return nil
	})
	return out, err
}
