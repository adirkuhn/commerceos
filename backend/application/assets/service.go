// Package assets runs a shop's fixed assets: adding them (by hand or from
// a booked purchase line), changing, deleting and disposing of them,
// setting up their ledger accounts, and the asset register. The books
// post their entries (application/posting) on the events recorded here.
package assets

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/ledger"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Store keeps assets (repositories.FixedAssetRepo).
type Store interface {
	assets.Repository
	// PostedMonths are an asset's months whose depreciation entry stands,
	// month -> entry id.
	PostedMonths(ctx context.Context, assetID string) (map[time.Time]string, error)
}

// Chart reads and adds ledger accounts (ledger.Repository).
type Chart interface {
	List(ctx context.Context) ([]ledger.Account, error)
	CreateAll(ctx context.Context, accounts []ledger.Account) error
}

// Roles gives accounts their role (repositories.StockBooksRepo).
type Roles interface {
	AssignRoles(ctx context.Context, roles map[ledger.Role]string) error
}

// Documents reads incoming documents (incoming.Repository).
type Documents interface {
	Get(ctx context.Context, id string) (*incoming.Document, error)
}

// Deps are what the service needs.
type Deps struct {
	DB        *gorm.DB
	Store     Store
	Chart     Chart
	Roles     Roles
	Setups    ledger.SetupRepository
	Settings  settingsDomain.Repository
	Documents Documents
	Outbox    eventrecord.Enqueuer
	Now       func() time.Time
}

type Service struct{ d Deps }

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}
}

func (s *Service) now() time.Time { return s.d.Now().UTC() }

func (s *Service) today() time.Time {
	n := s.now()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// Account is a ledger account as the asset screens show it.
type Account struct {
	ID, Code, Name string
}

// Accounts is whether the chart is set up and the account of each fixed
// asset role (zero when the chart has none).
type Accounts struct {
	Ledger bool
	Roles  map[ledger.Role]Account
}

// Complete reports whether every fixed asset role has an account.
func (a Accounts) Complete() bool {
	for _, r := range ledger.AssetRoles() {
		if a.Roles[r].ID == "" {
			return false
		}
	}
	return true
}

func (s *Service) Accounts(ctx context.Context) (Accounts, error) {
	var out Accounts
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		out, _, err = s.accounts(ctx)
		return err
	})
	return out, err
}

func (s *Service) accounts(ctx context.Context) (Accounts, []ledger.Account, error) {
	out := Accounts{Roles: map[ledger.Role]Account{}}
	setup, err := s.d.Setups.Get(ctx)
	if err != nil || setup == nil {
		return out, nil, err
	}
	out.Ledger = true
	chart, err := s.d.Chart.List(ctx)
	if err != nil {
		return out, nil, err
	}
	for _, a := range chart {
		for _, r := range ledger.AssetRoles() {
			if a.Role == r {
				out.Roles[r] = Account{ID: a.ID, Code: a.Code, Name: a.Name}
			}
		}
	}
	return out, chart, nil
}

// SetUpAccounts gives the chart the fixed asset accounts it lacks: picks
// names existing accounts per role, the rest are found by their RGS code
// or added.
func (s *Service) SetUpAccounts(ctx context.Context, picks map[ledger.Role]string) (Accounts, error) {
	var out Accounts
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		setup, err := s.d.Setups.Get(ctx)
		if err != nil {
			return err
		}
		if setup == nil {
			return ledger.ErrNotSetUp
		}
		shop, err := s.d.Settings.Get(ctx)
		if err != nil {
			return err
		}
		chart, err := s.d.Chart.List(ctx)
		if err != nil {
			return err
		}
		plan, err := ledger.PlanAssetAccounts(chart, picks, setup.Scheme, string(shop.Language))
		if err != nil {
			return err
		}
		if len(plan.Assign) > 0 {
			if err := s.d.Roles.AssignRoles(ctx, plan.Assign); err != nil {
				return err
			}
		}
		for i := range plan.Create {
			plan.Create[i].TenantID = tenant.IDFromContext(ctx)
			plan.Create[i].Position = len(chart) + i
		}
		if len(plan.Create) > 0 {
			if err := s.d.Chart.CreateAll(ctx, plan.Create); err != nil {
				return err
			}
		}
		if err := eventrecord.Record(ctx, s.d.Outbox, events.AssetAccountsSetUp, tenant.IDFromContext(ctx),
			eventrecord.Data{"assigned": len(plan.Assign), "created": len(plan.Create)}); err != nil {
			return err
		}
		out, _, err = s.accounts(ctx)
		return err
	})
	return out, err
}

// Input is what an asset is added or changed with. Accounts left empty
// take the fixed asset role accounts; StartMonth nil starts the month it
// was bought.
type Input struct {
	Name                  string
	Description           string
	AssetAccountID        string
	DepreciationAccountID string
	ExpenseAccountID      string
	PurchaseDate          time.Time
	Cost                  int64
	Residual              int64
	LifeMonths            int
	StartMonth            *time.Time
	From                  *assets.FromLine
	// ProrateFirstMonth writes off only the days the asset was had in the
	// month it was bought (as the books it came from did); nil keeps what
	// the asset has, off for a new one.
	ProrateFirstMonth *bool
}

func (s *Service) fill(ctx context.Context, a *assets.Asset, in Input) error {
	acc, chart, err := s.accounts(ctx)
	if err != nil {
		return err
	}
	if !acc.Ledger {
		return ledger.ErrNotSetUp
	}
	pick := func(given string, role ledger.Role) string {
		if given != "" {
			return given
		}
		return acc.Roles[role].ID
	}
	a.Name, a.Description = in.Name, in.Description
	a.AssetAccountID = pick(in.AssetAccountID, ledger.RoleFixedAssets)
	a.DepreciationAccountID = pick(in.DepreciationAccountID, ledger.RoleAccumulatedDepreciation)
	a.ExpenseAccountID = pick(in.ExpenseAccountID, ledger.RoleDepreciation)
	a.PurchaseDate, a.Cost, a.Residual, a.LifeMonths = in.PurchaseDate, in.Cost, in.Residual, in.LifeMonths
	a.StartMonth = in.PurchaseDate
	if in.StartMonth != nil {
		a.StartMonth = *in.StartMonth
	}
	if in.ProrateFirstMonth != nil {
		a.ProrateFirstMonth = *in.ProrateFirstMonth
	}
	a.Normalize()
	if err := a.Validate(); err != nil {
		return err
	}
	known := map[string]bool{}
	for _, x := range chart {
		known[x.ID] = true
	}
	for _, id := range []string{a.AssetAccountID, a.DepreciationAccountID, a.ExpenseAccountID} {
		if !known[id] {
			return assets.ErrAccountUnknown
		}
	}
	return nil
}

// checkLine makes sure a purchase line can become an asset: a line of a
// booked purchase invoice or receipt, not an asset already.
func (s *Service) checkLine(ctx context.Context, line assets.FromLine, self string) error {
	doc, err := s.d.Documents.Get(ctx, line.DocumentID)
	if err != nil {
		if err == incoming.ErrNotFound {
			return assets.ErrLineNotUsable
		}
		return err
	}
	if doc.Status != incoming.Booked || !doc.Kind.Payable() || doc.Kind.Sign() < 0 {
		return assets.ErrLineNotUsable
	}
	found := false
	for _, l := range doc.Lines {
		if l.Position == line.Position {
			found = true
		}
	}
	if !found {
		return assets.ErrLineNotUsable
	}
	other, err := s.d.Store.ByLine(ctx, line)
	if err != nil {
		return err
	}
	if other != nil && other.ID != self {
		return assets.ErrLineAlreadyAsset
	}
	return nil
}

func assetData(a *assets.Asset) eventrecord.Data {
	d := eventrecord.Data{"cost_minor": a.Cost, "residual_minor": a.Residual, "life_months": a.LifeMonths,
		"purchase_date": a.PurchaseDate.Format("2006-01-02"), "start_month": a.StartMonth.Format("2006-01"),
		"from_purchase_line": a.From != nil}
	if a.From != nil {
		d["incoming_document_id"] = a.From.DocumentID
	}
	return d
}

func (s *Service) Create(ctx context.Context, in Input) (*assets.Asset, error) {
	var out *assets.Asset
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		now := s.now()
		a := &assets.Asset{TenantID: tenant.IDFromContext(ctx), From: in.From, CreatedAt: now, UpdatedAt: now}
		if err := s.fill(ctx, a, in); err != nil {
			return err
		}
		if a.From != nil {
			if err := s.checkLine(ctx, *a.From, ""); err != nil {
				return err
			}
		}
		if err := s.d.Store.Create(ctx, a); err != nil {
			return err
		}
		out = a
		return eventrecord.Record(ctx, s.d.Outbox, events.AssetCreated, a.ID, assetData(a))
	})
	return out, err
}

func (s *Service) Update(ctx context.Context, id string, in Input) (*assets.Asset, error) {
	var out *assets.Asset
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		a, err := s.d.Store.Get(ctx, id)
		if err != nil {
			return err
		}
		if a.DisposedOn != nil {
			return assets.ErrDisposed
		}
		if !sameLine(a.From, in.From) {
			return assets.ErrFromLineImmutable
		}
		if err := s.fill(ctx, a, in); err != nil {
			return err
		}
		a.UpdatedAt = s.now()
		if err := s.d.Store.Update(ctx, a); err != nil {
			return err
		}
		out = a
		return eventrecord.Record(ctx, s.d.Outbox, events.AssetUpdated, a.ID, assetData(a))
	})
	return out, err
}

func sameLine(a, b *assets.FromLine) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Delete takes an asset off the shop's list; the books reverse what it
// posted.
func (s *Service) Delete(ctx context.Context, id string) error {
	return tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		if _, err := s.d.Store.Get(ctx, id); err != nil {
			return err
		}
		if err := s.d.Store.Delete(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.AssetDeleted, id, eventrecord.Data{})
	})
}

// DisposeInput is how an asset went: the day, and what it was sold for
// booked on which account.
type DisposeInput struct {
	On                time.Time
	Proceeds          int64
	ProceedsAccountID *string
}

func (s *Service) Dispose(ctx context.Context, id string, in DisposeInput) (*assets.Asset, error) {
	var out *assets.Asset
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		a, err := s.d.Store.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := a.Dispose(in.On, in.Proceeds, in.ProceedsAccountID, s.now()); err != nil {
			return err
		}
		if a.ProceedsAccountID != nil {
			_, chart, err := s.accounts(ctx)
			if err != nil {
				return err
			}
			if !inChart(chart, *a.ProceedsAccountID) {
				return assets.ErrAccountUnknown
			}
		}
		if err := s.d.Store.Update(ctx, a); err != nil {
			return err
		}
		out = a
		d, _ := a.Disposal()
		return eventrecord.Record(ctx, s.d.Outbox, events.AssetDisposed, a.ID, eventrecord.Data{
			"disposed_on": d.On.Format("2006-01-02"), "proceeds_minor": d.Proceeds, "result_minor": d.Result})
	})
	return out, err
}

func inChart(chart []ledger.Account, id string) bool {
	for _, a := range chart {
		if a.ID == id {
			return true
		}
	}
	return false
}

func (s *Service) UndoDisposal(ctx context.Context, id string) (*assets.Asset, error) {
	var out *assets.Asset
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		a, err := s.d.Store.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := a.UndoDisposal(s.now()); err != nil {
			return err
		}
		if err := s.d.Store.Update(ctx, a); err != nil {
			return err
		}
		out = a
		return eventrecord.Record(ctx, s.d.Outbox, events.AssetRestored, a.ID, eventrecord.Data{})
	})
	return out, err
}

// Row is an asset in the list, valued on a day.
type Row struct {
	Asset       assets.Asset
	Accumulated int64
	BookValue   int64
}

func row(a assets.Asset, asOf time.Time) Row {
	acc := a.Accumulated(asOf)
	if a.DisposedOn != nil && !a.DisposedOn.After(asOf) {
		acc = 0
	}
	return Row{Asset: a, Accumulated: acc, BookValue: a.BookValue(asOf)}
}

// List is the shop's assets valued today.
func (s *Service) List(ctx context.Context, f assets.Filter) ([]Row, error) {
	var out []Row
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		list, err := s.d.Store.List(ctx, f)
		if err != nil {
			return err
		}
		today := s.today()
		out = make([]Row, len(list))
		for i, a := range list {
			out[i] = row(a, today)
		}
		return nil
	})
	return out, err
}

// ScheduleMonth is one month of an asset's schedule as its page shows
// it: written off by now or still to come, and its entry once posted.
type ScheduleMonth struct {
	assets.Month
	// Written: the month is over (and the asset not disposed of before).
	Written bool
	// After is what is written off once this month is.
	After   int64
	EntryID string
}

// Detail is an asset with its schedule, valued today.
type Detail struct {
	Row
	Schedule []ScheduleMonth
}

func (s *Service) Get(ctx context.Context, id string) (*Detail, error) {
	var out *Detail
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		a, err := s.d.Store.Get(ctx, id)
		if err != nil {
			return err
		}
		posted, err := s.d.Store.PostedMonths(ctx, id)
		if err != nil {
			return err
		}
		today := s.today()
		d := &Detail{Row: row(*a, today)}
		var after int64
		for _, m := range a.Schedule() {
			if a.DisposedOn != nil && m.End().After(*a.DisposedOn) {
				break
			}
			after += m.Amount
			d.Schedule = append(d.Schedule, ScheduleMonth{Month: m, Written: a.Written(m, today), After: after, EntryID: posted[m.Month]})
		}
		out = d
		return nil
	})
	return out, err
}

// Register is the asset register over from to to.
func (s *Service) Register(ctx context.Context, from, to time.Time) (assets.Register, error) {
	var out assets.Register
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		list, err := s.d.Store.List(ctx, assets.Filter{})
		if err != nil {
			return err
		}
		out = assets.NewRegister(list, from, to)
		return nil
	})
	return out, err
}
