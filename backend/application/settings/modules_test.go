package settings_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appsettings "github.com/adirkuhn/commerceos/application/settings"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
)

type stubModuleRepo struct {
	saved   map[settingsDomain.Module]bool
	getErr  error
	setErr  error
	setCall []settingsDomain.Module
}

func (s *stubModuleRepo) Choices(context.Context) (map[settingsDomain.Module]bool, error) {
	return s.saved, s.getErr
}

func (s *stubModuleRepo) SetChoice(_ context.Context, id settingsDomain.Module, enabled bool, _ time.Time) error {
	if s.setErr != nil {
		return s.setErr
	}
	if s.saved == nil {
		s.saved = map[settingsDomain.Module]bool{}
	}
	s.saved[id] = enabled
	s.setCall = append(s.setCall, id)
	return nil
}

func stateOf(list []settingsDomain.ModuleState, id settingsDomain.Module) bool {
	for _, m := range list {
		if m.ID == id {
			return m.Enabled
		}
	}
	return false
}

func TestListModules_defaults(t *testing.T) {
	uc := appsettings.NewListModulesUseCase(newMockGormDB(t), &stubModuleRepo{})

	list, err := uc.Execute(companyCtx())

	require.NoError(t, err)
	assert.Len(t, list, len(settingsDomain.Modules()))
	assert.True(t, stateOf(list, settingsDomain.ModuleMarketing))
	assert.False(t, stateOf(list, settingsDomain.ModuleAssistant))
}

func TestListModules_repoError(t *testing.T) {
	uc := appsettings.NewListModulesUseCase(newMockGormDB(t), &stubModuleRepo{getErr: errBoom})

	_, err := uc.Execute(companyCtx())

	assert.ErrorIs(t, err, errBoom)
}

func TestUpdateModule_turnsOffAndRecordsEvent(t *testing.T) {
	repo := &stubModuleRepo{}
	outbox := &eventrecordtest.Outbox{}
	uc := appsettings.NewUpdateModuleUseCase(newMockGormDB(t), repo, outbox)

	list, err := uc.Execute(companyCtx(), "marketing", false)

	require.NoError(t, err)
	assert.False(t, stateOf(list, settingsDomain.ModuleMarketing))
	assert.Equal(t, map[settingsDomain.Module]bool{settingsDomain.ModuleMarketing: false}, repo.saved)
	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "settings.module.updated", e.Subject)
	assert.Equal(t, "tenant-1", e.Payload["entity_id"])
	assert.Equal(t, map[string][2]any{"marketing": {true, false}}, e.Changes())
}

func TestUpdateModule_theFormerCoreCanBeTurnedOff(t *testing.T) {
	repo := &stubModuleRepo{saved: map[settingsDomain.Module]bool{
		settingsDomain.ModuleSales: false, settingsDomain.ModuleInvoices: false, settingsDomain.ModuleBuying: false,
	}}
	outbox := &eventrecordtest.Outbox{}
	uc := appsettings.NewUpdateModuleUseCase(newMockGormDB(t), repo, outbox)

	list, err := uc.Execute(companyCtx(), "contacts", false)

	require.NoError(t, err)
	assert.False(t, stateOf(list, settingsDomain.ModuleContacts))
	assert.Equal(t, []settingsDomain.Module{settingsDomain.ModuleContacts}, repo.setCall)
	assert.Len(t, outbox.Subjects(), 1)
}

func TestUpdateModule_errors(t *testing.T) {
	cases := []struct {
		name    string
		repo    *stubModuleRepo
		module  string
		enabled bool
		want    error
	}{
		{"unknown", &stubModuleRepo{}, "nope", true, settingsDomain.ErrUnknownModule},
		{"needed by sales", &stubModuleRepo{}, "catalog", false, settingsDomain.ErrModuleInUse},
		{"in use", &stubModuleRepo{}, "warehouse", false, settingsDomain.ErrModuleInUse},
		{"read fails", &stubModuleRepo{getErr: errBoom}, "marketing", false, errBoom},
		{"write fails", &stubModuleRepo{setErr: errBoom}, "marketing", false, errBoom},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outbox := &eventrecordtest.Outbox{}
			uc := appsettings.NewUpdateModuleUseCase(newMockGormDB(t), tc.repo, outbox)

			_, err := uc.Execute(companyCtx(), tc.module, tc.enabled)

			assert.ErrorIs(t, err, tc.want)
			assert.Empty(t, outbox.Subjects())
		})
	}
}

func TestModuleGate(t *testing.T) {
	gate := appsettings.NewModuleGate(newMockGormDB(t), &stubModuleRepo{saved: map[settingsDomain.Module]bool{settingsDomain.ModuleReports: false}})

	on, err := gate.Enabled(companyCtx(), settingsDomain.ModuleReports)
	require.NoError(t, err)
	assert.False(t, on)
}

func TestModuleGate_repoError(t *testing.T) {
	gate := appsettings.NewModuleGate(newMockGormDB(t), &stubModuleRepo{getErr: errBoom})

	_, err := gate.Enabled(companyCtx(), settingsDomain.ModuleReports)
	assert.ErrorIs(t, err, errBoom)
}

type stubStarter struct {
	calls int
	err   error
}

func (s *stubStarter) Start(context.Context) error {
	s.calls++
	return s.err
}

func TestUpdateModule_startsAModuleWhenItIsTurnedOn(t *testing.T) {
	starter := &stubStarter{}
	uc := appsettings.NewUpdateModuleUseCase(newMockGormDB(t), &stubModuleRepo{}, &eventrecordtest.Outbox{}).
		WithStarter(settingsDomain.ModuleInvoices, starter)

	_, err := uc.Execute(companyCtx(), "invoices", true)

	require.NoError(t, err)
	assert.Equal(t, 1, starter.calls)
}

func TestUpdateModule_doesNotStartAModuleThatWasOnOrIsTurnedOff(t *testing.T) {
	starter := &stubStarter{}
	repo := &stubModuleRepo{saved: map[settingsDomain.Module]bool{settingsDomain.ModuleInvoices: true}}
	update := func() *appsettings.UpdateModuleUseCase {
		return appsettings.NewUpdateModuleUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{}).
			WithStarter(settingsDomain.ModuleInvoices, starter)
	}

	_, err := update().Execute(companyCtx(), "invoices", true)
	require.NoError(t, err)
	_, err = update().Execute(companyCtx(), "invoices", false)
	require.NoError(t, err)

	assert.Zero(t, starter.calls)
}

func TestUpdateModule_failsWhenTheModuleCannotStart(t *testing.T) {
	uc := appsettings.NewUpdateModuleUseCase(newMockGormDB(t), &stubModuleRepo{}, &eventrecordtest.Outbox{}).
		WithStarter(settingsDomain.ModuleInvoices, &stubStarter{err: errBoom})

	_, err := uc.Execute(companyCtx(), "invoices", true)

	assert.ErrorIs(t, err, errBoom)
}
