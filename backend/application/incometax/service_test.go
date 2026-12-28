package incometax_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appincometax "github.com/adirkuhn/commerceos/application/incometax"
	appowners "github.com/adirkuhn/commerceos/application/owners"
	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/incometax"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func ctx() context.Context {
	return tenant.WithRole(tenant.WithTenantID(context.Background(), "11111111-1111-1111-1111-111111111111"), tenant.RoleCustomerOwner)
}

func anyTx(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 50; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

func date(s string) time.Time {
	d, _ := time.Parse(time.DateOnly, s)
	return d
}

var y2025 = periods.Year{ID: "y25", Start: date("2025-01-01"), End: date("2025-12-31")}

// --- fakes ---

type splits struct {
	split appowners.YearSplit
	err   error
}

func (s *splits) Split(context.Context, string) (appowners.YearSplit, error) { return s.split, s.err }

type store struct {
	set map[string][]incometax.Correction
	err error
}

func (s *store) Corrections(context.Context, string) (map[string][]incometax.Correction, error) {
	return s.set, s.err
}

func (s *store) SetCorrections(_ context.Context, _ string, partnerID string, cs []incometax.Correction) error {
	if s.err != nil {
		return s.err
	}
	s.set[partnerID] = cs
	return nil
}

type settings struct {
	year  incometax.YearSettings
	facts map[string]incometax.Facts
	err   error
}

func (s *settings) YearSettings(context.Context, string) (incometax.YearSettings, error) {
	return s.year, s.err
}
func (s *settings) SetParams(_ context.Context, _ string, p *incometax.Params) error {
	s.year.Params = p
	return s.err
}
func (s *settings) SetKIAExcluded(_ context.Context, _ string, ids []string) error {
	s.year.KIAExcluded = ids
	return s.err
}
func (s *settings) Facts(context.Context, string) (map[string]incometax.Facts, error) {
	return s.facts, s.err
}
func (s *settings) SetFacts(_ context.Context, _, partnerID string, f incometax.Facts) error {
	s.facts[partnerID] = f
	return s.err
}

type investments struct {
	list []assets.Asset
	err  error
}

func (i *investments) List(context.Context, assets.Filter) ([]assets.Asset, error) {
	return i.list, i.err
}

type chart struct{ accounts []ledger.Account }

func (c *chart) List(context.Context) ([]ledger.Account, error) { return c.accounts, nil }

type books struct {
	on    map[string][]journal.Balance
	moves []journal.Balance
	err   error
}

func (b *books) BalancesOn(_ context.Context, dates []time.Time) ([][]journal.Balance, error) {
	out := make([][]journal.Balance, len(dates))
	for i, d := range dates {
		out[i] = b.on[d.Format(time.DateOnly)]
	}
	return out, b.err
}

func (b *books) MovementsIn(context.Context, []journal.Span) ([][]journal.Balance, error) {
	return [][]journal.Balance{b.moves}, b.err
}

type outbox struct{ subjects []string }

func (o *outbox) Enqueue(_ context.Context, subject, _ string, _ []byte, _ time.Time) error {
	o.subjects = append(o.subjects, subject)
	return nil
}

func debit(id string, minor int64) journal.Balance {
	return journal.Balance{AccountID: id, DebitMinor: minor}
}
func credit(id string, minor int64) journal.Balance {
	return journal.Balance{AccountID: id, CreditMinor: minor}
}

type world struct {
	svc    *appincometax.Service
	splits *splits
	store  *store
	books  *books
	out    *outbox
	sets   *settings
	assets *investments
}

var anna = owners.Partner{ID: "a", Number: 1, Name: "Anna", CapitalAccountID: "cap-a", DepositsAccountID: "dep-a", WithdrawalsAccountID: "wd-a"}
var bo = owners.Partner{ID: "b", Number: 2, Name: "Bo", CapitalAccountID: "cap-b", DepositsAccountID: "dep-b", WithdrawalsAccountID: "wd-b"}

func newWorld(t *testing.T) *world {
	w := &world{
		splits: &splits{split: appowners.YearSplit{Year: y2025, Form: owners.VOF, Partners: []owners.Partner{anna, bo}, Set: true,
			Split:       owners.Split{YearID: "y25", Shares: []owners.Share{{PartnerID: "a", ShareBasisPoints: 5000}, {PartnerID: "b", ShareBasisPoints: 5000}}},
			ResultMinor: 100000, CapitalAtStart: map[string]int64{"a": 20000},
			Allocations: []owners.Allocation{{PartnerID: "a", LabourFeeMinor: 20000, ShareMinor: 40000, TotalMinor: 60000}, {PartnerID: "b", ShareMinor: 40000, TotalMinor: 40000}}}},
		store:  &store{set: map[string][]incometax.Correction{}},
		books:  &books{on: map[string][]journal.Balance{}},
		out:    &outbox{},
		sets:   &settings{facts: map[string]incometax.Facts{}},
		assets: &investments{},
	}
	ch := &chart{accounts: []ledger.Account{
		{ID: "bank", Code: "1100", Type: ledger.LiquidAssets, Taxonomy: "BLimBanRba"},
		{ID: "cap-a", Code: "0510", Type: ledger.Equity, Taxonomy: "BEivKapOnd"},
		{ID: "wd-a", Code: "0512", Type: ledger.Equity, Taxonomy: "BEivKapPro"},
		{ID: "dep-a", Code: "0511", Type: ledger.Equity, Taxonomy: "BEivKapPrs"},
		{ID: "cap-b", Code: "0520", Type: ledger.Equity, Taxonomy: "BEivKa2Ond"},
		{ID: "sales", Code: "8000", Type: ledger.Revenue, Taxonomy: "WOmzNopOlh"},
	}}
	w.svc = appincometax.NewService(appincometax.Deps{DB: anyTx(t), Splits: w.splits, Store: w.store, Chart: ch, Books: w.books, Outbox: w.out,
		Settings: w.sets, Assets: w.assets})
	return w
}

func TestIncomeTaxOfAYear(t *testing.T) {
	w := newWorld(t)
	// Start: 20,000 in the bank, Anna's capital. The year: 100,000 sales,
	// Anna withdrew 7,000 and put 1,000 in.
	w.books.on["2024-12-31"] = []journal.Balance{debit("bank", 20000), credit("cap-a", 20000)}
	w.books.on["2025-12-31"] = []journal.Balance{debit("bank", 114000), credit("cap-a", 20000), debit("wd-a", 7000), credit("dep-a", 1000), credit("sales", 100000)}
	w.books.moves = []journal.Balance{debit("bank", 94000), debit("wd-a", 7000), credit("dep-a", 1000), credit("sales", 100000)}
	w.store.set["a"] = []incometax.Correction{{Description: "Fines", AmountMinor: 500}}

	r, err := w.svc.IncomeTax(ctx(), "y25")
	require.NoError(t, err)
	assert.Equal(t, y2025, r.Year)
	assert.Equal(t, owners.VOF, r.Form)
	assert.NoError(t, r.SplitProblem)
	assert.Equal(t, int64(100000), r.Results.ResultMinor)
	assert.Equal(t, int64(114000), r.Balance.AssetsEndMinor)
	assert.Equal(t, int64(114000), r.Balance.LiabilitiesEndMinor)

	require.Len(t, r.Partners, 2)
	a := r.Partners[0]
	assert.Equal(t, "Anna", a.Partner.Name)
	assert.Equal(t, int64(60000), a.Allocation.TotalMinor)
	assert.Equal(t, int64(500), a.CorrectionsMinor)
	assert.Equal(t, int64(60500), a.ProfitMinor)
	assert.Equal(t, incometax.Capital{StartMinor: 20000, ProfitMinor: 60000, DepositsMinor: 1000, WithdrawalsMinor: 7000, EndMinor: 74000}, a.Capital)
	b := r.Partners[1]
	assert.Empty(t, b.Corrections)
	assert.Equal(t, int64(40000), b.ProfitMinor)
	assert.Equal(t, int64(40000), b.Capital.EndMinor)
}

func TestIncomeTaxKeepsTheSplitsProblem(t *testing.T) {
	w := newWorld(t)
	w.splits.split.Problem = owners.ErrSplitMissing
	w.splits.split.Allocations = nil
	r, err := w.svc.IncomeTax(ctx(), "y25")
	require.NoError(t, err)
	assert.ErrorIs(t, r.SplitProblem, owners.ErrSplitMissing)
	assert.Equal(t, int64(0), r.Partners[0].Allocation.TotalMinor)
}

func TestIncomeTaxErrors(t *testing.T) {
	w := newWorld(t)
	w.splits.err = periods.ErrYearNotFound
	_, err := w.svc.IncomeTax(ctx(), "nope")
	assert.ErrorIs(t, err, periods.ErrYearNotFound)

	w = newWorld(t)
	w.books.err = errors.New("db down")
	_, err = w.svc.IncomeTax(ctx(), "y25")
	assert.ErrorContains(t, err, "db down")

	w = newWorld(t)
	w.store.err = errors.New("db down")
	_, err = w.svc.IncomeTax(ctx(), "y25")
	assert.ErrorContains(t, err, "db down")
}

func TestSetCorrections(t *testing.T) {
	w := newWorld(t)
	r, err := w.svc.SetCorrections(ctx(), "y25", "b", []incometax.Correction{{Description: " Car ", AmountMinor: 1200}})
	require.NoError(t, err)
	assert.Equal(t, []incometax.Correction{{Description: "Car", AmountMinor: 1200}}, w.store.set["b"])
	assert.Equal(t, int64(41200), r.Partners[1].ProfitMinor)
	assert.Equal(t, []string{"bookkeeping.income_tax_corrections.set"}, w.out.subjects)

	// A closed year still takes them: the return comes after the close.
	w.splits.split.Year.ClosedAt = &time.Time{}
	_, err = w.svc.SetCorrections(ctx(), "y25", "b", nil)
	require.NoError(t, err)
	assert.Empty(t, w.store.set["b"])
}

func TestSetCorrectionsRefuses(t *testing.T) {
	w := newWorld(t)
	_, err := w.svc.SetCorrections(ctx(), "y25", "zed", nil)
	assert.ErrorIs(t, err, owners.ErrPartnerNotFound, "only a partner of the year")
	_, err = w.svc.SetCorrections(ctx(), "y25", "a", []incometax.Correction{{Description: "x"}})
	assert.ErrorIs(t, err, incometax.ErrCorrectionAmount)
	w.splits.err = periods.ErrYearNotFound
	_, err = w.svc.SetCorrections(ctx(), "nope", "a", nil)
	assert.ErrorIs(t, err, periods.ErrYearNotFound)
	w = newWorld(t)
	w.store.err = errors.New("db down")
	_, err = w.svc.SetCorrections(ctx(), "y25", "a", nil)
	assert.ErrorContains(t, err, "db down")
	assert.Empty(t, w.out.subjects)
}
