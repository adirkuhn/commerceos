package deliveries_test

import (
	"context"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// newMockGormDB satisfies n tenant.WithTenant Begin/set_config/Commit
// sequences (same helper as the other application packages).
func newMockGormDB(t *testing.T, n int) *gorm.DB {
	t.Helper()
	mockDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { mockDB.Close() })
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB}), &gorm.Config{})
	require.NoError(t, err)
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < n; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	return gormDB
}

func ctxAs(role tenant.Role) context.Context {
	return tenant.WithRole(tenant.WithTenantID(context.Background(), "tenant-1"), role)
}

type fakeSettingsRepo struct {
	saved    *deliveriesDomain.Settings
	upserted *deliveriesDomain.Settings
	err      error
}

func (f *fakeSettingsRepo) Get(context.Context) (*deliveriesDomain.Settings, error) {
	return f.saved, f.err
}

func (f *fakeSettingsRepo) Upsert(_ context.Context, s *deliveriesDomain.Settings) error {
	f.upserted = s
	return f.err
}
