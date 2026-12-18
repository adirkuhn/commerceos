//go:build integration

package repositories_test

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// migrator moves one test database up and down the migrations. It is a
// goose Provider, which keeps its state to itself: unlike goose's package
// functions (a global dialect, file system and options) it is safe while
// other tests migrate their own databases, so migration tests run in
// parallel too (GitHub issue 168).
type migrator struct {
	t *testing.T
	p *goose.Provider
}

// newMigrator opens its own connection to dsn, closed when the test ends.
func newMigrator(t *testing.T, dsn string) *migrator {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return &migrator{t: t, p: newProvider(t, db)}
}

// newMigratorOn migrates the database db is connected to, over db's pool.
func newMigratorOn(t *testing.T, db *gorm.DB) *migrator {
	t.Helper()
	sqlDB, err := db.DB()
	require.NoError(t, err)
	return &migrator{t: t, p: newProvider(t, sqlDB)}
}

func newProvider(t *testing.T, db *sql.DB) *goose.Provider {
	t.Helper()
	p, err := newGooseProvider(db)
	require.NoError(t, err)
	return p
}

func newGooseProvider(db *sql.DB) (*goose.Provider, error) {
	return goose.NewProvider(goose.DialectPostgres, db, os.DirFS(migrationsDir), goose.WithAllowOutofOrder(true))
}

// DownTo rolls back every migration newer than version.
func (m *migrator) DownTo(version int64) {
	m.t.Helper()
	_, err := m.p.DownTo(context.Background(), version)
	require.NoError(m.t, err)
}

// UpTo applies every migration up to and including version.
func (m *migrator) UpTo(version int64) {
	m.t.Helper()
	_, err := m.p.UpTo(context.Background(), version)
	require.NoError(m.t, err)
}

// Up applies every migration.
func (m *migrator) Up() {
	m.t.Helper()
	_, err := m.p.Up(context.Background())
	require.NoError(m.t, err)
}

// Version is the newest migration applied.
func (m *migrator) Version() int64 {
	m.t.Helper()
	v, err := m.p.GetDBVersion(context.Background())
	require.NoError(m.t, err)
	return v
}

// roundTripBaseline is how far back the round trip goes: the oldest
// version a migration test starts from.
const roundTripBaseline = 231

// Every migration since the baseline goes down and comes up again, once.
// The tests of single migrations only step between their own version and
// the one before it; this is the one test that rolls back from the newest
// migration, so a Down that no longer works is caught here (GitHub issue
// 168).
func TestMigrations_Integration_downToBaselineAndUpAgain(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	mig := newMigrator(t, dsn)
	head := mig.Version()

	mig.DownTo(roundTripBaseline)
	require.Equal(t, int64(roundTripBaseline), mig.Version())

	mig.Up()
	require.Equal(t, head, mig.Version())
}
