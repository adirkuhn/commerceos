package fx_test

import (
	"context"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const shopID = "11111111-1111-1111-1111-111111111111"

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 100; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

func shopCtx() context.Context  { return tenant.WithTenantID(context.Background(), shopID) }
func adminCtx() context.Context { return tenant.WithRole(shopCtx(), tenant.RoleCustomerAdmin) }
func staffCtx() context.Context { return tenant.WithRole(shopCtx(), tenant.RoleCustomerUser) }

// memRates keeps rates in memory, per tenant, with the repository's rules.
type memRates struct {
	rows []fx.ExchangeRate
	seq  int
}

func (m *memRates) of(ctx context.Context, base string) []fx.ExchangeRate {
	var out []fx.ExchangeRate
	for _, r := range m.rows {
		if r.TenantID == tenant.IDFromContext(ctx) && r.BaseCurrency == base {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].RateDate.Equal(out[j].RateDate) {
			return out[i].RateDate.After(out[j].RateDate)
		}
		return out[i].Source == fx.SourceManual && out[j].Source != fx.SourceManual
	})
	return out
}

func (m *memRates) FindByCurrency(context.Context, string) (*fx.ExchangeRate, error) {
	return nil, nil
}

func (m *memRates) RateOn(ctx context.Context, base, c string, d time.Time) (*fx.ExchangeRate, error) {
	for _, r := range m.of(ctx, base) {
		if r.CurrencyCode == c && !r.RateDate.After(d) {
			return &r, nil
		}
	}
	return nil, nil
}

func (m *memRates) Current(ctx context.Context, base string, d time.Time) ([]fx.ExchangeRate, error) {
	seen := map[string]bool{}
	var out []fx.ExchangeRate
	for _, r := range m.of(ctx, base) {
		if !seen[r.CurrencyCode] && !r.RateDate.After(d) {
			seen[r.CurrencyCode] = true
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memRates) List(ctx context.Context, base string, f fx.ListFilter) ([]fx.ExchangeRate, error) {
	var out []fx.ExchangeRate
	for _, r := range m.of(ctx, base) {
		if f.CurrencyCode != "" && r.CurrencyCode != f.CurrencyCode {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (m *memRates) Find(ctx context.Context, base, c string, d time.Time, s fx.Source) (*fx.ExchangeRate, error) {
	for _, r := range m.of(ctx, base) {
		if r.CurrencyCode == c && r.RateDate.Equal(d) && r.Source == s {
			return &r, nil
		}
	}
	return nil, nil
}

func (m *memRates) Save(ctx context.Context, r *fx.ExchangeRate) error {
	if r.TenantID == "" {
		r.TenantID = tenant.IDFromContext(ctx)
	}
	for i, x := range m.rows {
		if x.TenantID == r.TenantID && x.BaseCurrency == r.BaseCurrency && x.CurrencyCode == r.CurrencyCode && x.RateDate.Equal(r.RateDate) && x.Source == r.Source {
			r.ID = x.ID
			m.rows[i] = *r
			return nil
		}
	}
	m.seq++
	r.ID = fmt.Sprintf("rate-%d", m.seq)
	m.rows = append(m.rows, *r)
	return nil
}

func (m *memRates) SaveMany(ctx context.Context, rs []fx.ExchangeRate) error {
	for i := range rs {
		if err := m.Save(ctx, &rs[i]); err != nil {
			return err
		}
	}
	return nil
}

func (m *memRates) Delete(_ context.Context, id string) error {
	for i, r := range m.rows {
		if r.ID == id {
			m.rows = append(m.rows[:i], m.rows[i+1:]...)
			return nil
		}
	}
	return nil
}

func (m *memRates) LatestDate(ctx context.Context, base string, s fx.Source) (*time.Time, error) {
	for _, r := range m.of(ctx, base) {
		if r.Source == s {
			d := r.RateDate
			return &d, nil
		}
	}
	return nil, nil
}

// memSettings keeps every shop's set-up and currency.
type memSettings struct {
	byShop   map[string]fx.Settings
	currency map[string]string
}

func newMemSettings() *memSettings {
	return &memSettings{byShop: map[string]fx.Settings{}, currency: map[string]string{shopID: "EUR"}}
}

func (m *memSettings) GetSettings(ctx context.Context) (*fx.Settings, error) {
	s, ok := m.byShop[tenant.IDFromContext(ctx)]
	if !ok {
		return &fx.Settings{TenantID: tenant.IDFromContext(ctx)}, nil
	}
	return &s, nil
}

func (m *memSettings) SaveSettings(ctx context.Context, s *fx.Settings) error {
	m.byShop[tenant.IDFromContext(ctx)] = *s
	return nil
}

func (m *memSettings) ECBShops(context.Context) ([]fx.ECBShop, error) {
	var out []fx.ECBShop
	for id, s := range m.byShop {
		if s.ECBEnabled {
			out = append(out, fx.ECBShop{TenantID: id, BaseCurrency: m.currency[id]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TenantID < out[j].TenantID })
	return out, nil
}

// Get is the shop's settings, for its currency and timezone.
func (m *memSettings) Get(ctx context.Context) (*settings.TenantSettings, error) {
	return &settings.TenantSettings{DefaultCurrency: m.currency[tenant.IDFromContext(ctx)], Timezone: "Europe/Amsterdam"}, nil
}

// fakeFeed serves fixed ECB days and counts the downloads.
type fakeFeed struct {
	days        []fx.ECBDay
	err         error
	latestCalls int
	histCalls   int
}

func (f *fakeFeed) Latest(context.Context) (fx.ECBDay, error) {
	f.latestCalls++
	if f.err != nil {
		return fx.ECBDay{}, f.err
	}
	return f.days[len(f.days)-1], nil
}

func (f *fakeFeed) Last90Days(context.Context) ([]fx.ECBDay, error) {
	f.histCalls++
	if f.err != nil {
		return nil, f.err
	}
	return f.days, nil
}
