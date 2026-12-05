package setup_test

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appsetup "github.com/adirkuhn/commerceos/application/setup"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/setup"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const (
	tenantID = "11111111-1111-1111-1111-111111111111"
	userID   = "22222222-2222-2222-2222-222222222222"
)

var now = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

func mockDB(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 20; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{SkipDefaultTransaction: true})
	require.NoError(t, err)
	return db
}

type store struct {
	facts       setup.Facts
	dismissedAt *time.Time
	dismissedBy string
	cleared     bool
}

func (s *store) Read(context.Context) (setup.Facts, error) {
	f := s.facts
	f.DismissedAt = s.dismissedAt
	return f, nil
}
func (s *store) SetDismissed(_ context.Context, at time.Time, by string) error {
	s.dismissedAt, s.dismissedBy = &at, by
	return nil
}
func (s *store) ClearDismissed(context.Context) error {
	s.dismissedAt, s.cleared = nil, true
	return nil
}

type moduleRepo struct{ choices map[settings.Module]bool }

func (m *moduleRepo) Choices(context.Context) (map[settings.Module]bool, error) {
	out := map[settings.Module]bool{}
	for k, v := range m.choices {
		out[k] = v
	}
	return out, nil
}
func (m *moduleRepo) SetChoice(_ context.Context, id settings.Module, on bool, _ time.Time) error {
	m.choices[id] = on
	return nil
}

type profiles struct{ p *settings.CompanyProfile }

func (p profiles) Get(context.Context) (*settings.CompanyProfile, error) { return p.p, nil }
func (p profiles) Upsert(context.Context, *settings.CompanyProfile) error {
	panic("the checklist never writes the profile")
}

type tenantSettings struct{ s *settings.TenantSettings }

func (t tenantSettings) Get(context.Context) (*settings.TenantSettings, error) { return t.s, nil }
func (t tenantSettings) Upsert(context.Context, *settings.TenantSettings) error {
	panic("the checklist never writes the tenant settings")
}

type fixture struct {
	svc     *appsetup.Service
	store   *store
	modules *moduleRepo
	outbox  *eventrecordtest.Outbox
}

func newFixture(t *testing.T) fixture {
	f := fixture{store: &store{}, modules: &moduleRepo{choices: map[settings.Module]bool{}}, outbox: &eventrecordtest.Outbox{}}
	f.svc = appsetup.NewService(appsetup.Deps{
		DB: mockDB(t), Store: f.store, Modules: f.modules,
		Profiles: profiles{p: &settings.CompanyProfile{LegalName: "Example Shop B.V."}},
		Settings: tenantSettings{s: &settings.TenantSettings{Timezone: "Europe/Amsterdam"}},
		Outbox:   f.outbox, Now: func() time.Time { return now },
	})
	return f
}

func asRole(role tenant.Role) context.Context {
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	ctx = tenant.WithUserID(ctx, userID)
	return tenant.WithRole(ctx, role)
}

func admin() context.Context { return asRole(tenant.RoleCustomerAdmin) }

func status(c setup.Checklist, s setup.Step) setup.Status {
	for _, it := range c.Items {
		if it.Step == s {
			return it.Status
		}
	}
	return ""
}

func TestGet_ReadsTheShop(t *testing.T) {
	f := newFixture(t)
	f.store.facts = setup.Facts{Email: setup.EmailConnected}
	c, err := f.svc.Get(admin())
	require.NoError(t, err)
	assert.Equal(t, setup.Done, status(c, setup.StepTimezone))
	assert.Equal(t, setup.Todo, status(c, setup.StepModules), "no module was ever chosen")
	assert.Equal(t, setup.Done, status(c, setup.StepEmail))
	assert.Equal(t, setup.Todo, status(c, setup.StepCompany), "the address is missing")
	assert.Empty(t, f.outbox.Events, "reading records nothing")
}

func TestGet_ModulesChosenOnceSaved(t *testing.T) {
	f := newFixture(t)
	f.modules.choices[settings.ModuleMarketing] = false
	c, err := f.svc.Get(admin())
	require.NoError(t, err)
	assert.Equal(t, setup.Done, status(c, setup.StepModules))
}

func TestEverything_AdminOnly(t *testing.T) {
	f := newFixture(t)
	staff := asRole(tenant.RoleCustomerUser)
	_, err := f.svc.Get(staff)
	assert.ErrorIs(t, err, setup.ErrAdminOnly)
	_, err = f.svc.Dismiss(staff)
	assert.ErrorIs(t, err, setup.ErrAdminOnly)
	_, err = f.svc.Restore(staff)
	assert.ErrorIs(t, err, setup.ErrAdminOnly)
	_, err = f.svc.KeepModules(staff)
	assert.ErrorIs(t, err, setup.ErrAdminOnly)
	assert.Nil(t, f.store.dismissedAt)
	assert.Empty(t, f.modules.choices)
}

func TestDismissAndRestore(t *testing.T) {
	f := newFixture(t)
	c, err := f.svc.Dismiss(admin())
	require.NoError(t, err)
	require.NotNil(t, c.DismissedAt)
	assert.Equal(t, now, *c.DismissedAt)
	assert.Equal(t, userID, f.store.dismissedBy)

	c, err = f.svc.Restore(admin())
	require.NoError(t, err)
	assert.Nil(t, c.DismissedAt)
	assert.True(t, f.store.cleared)

	assert.Equal(t, []string{"settings.setup_checklist.dismissed", "settings.setup_checklist.restored"}, f.outbox.Subjects())
	data := f.outbox.Events[0].Payload["data"].(map[string]any)
	assert.Equal(t, map[string]any{"done": float64(c.Done), "total": float64(c.Total)}, data, "only counts")
}

func TestKeepModules_SavesEveryModuleAsItIs(t *testing.T) {
	f := newFixture(t)
	f.modules.choices[settings.ModuleInvoices] = true
	c, err := f.svc.KeepModules(admin())
	require.NoError(t, err)
	assert.Equal(t, setup.Done, status(c, setup.StepModules))

	set := settings.NewModuleSet(nil)
	require.NoError(t, set.Change(settings.ModuleInvoices, true))
	for _, m := range settings.Modules() {
		on, ok := f.modules.choices[m.ID]
		require.True(t, ok, "%s saved", m.ID)
		assert.Equal(t, set.Enabled(m.ID), on, "%s keeps its state", m.ID)
	}
	assert.Equal(t, []string{"settings.modules.confirmed"}, f.outbox.Subjects())
	data := f.outbox.Events[0].Payload["data"].(map[string]any)
	assert.Contains(t, data, "enabled")
}
