package db

import (
	"bytes"
	"fmt"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// slowDB is a gorm connection as Open makes one, on a mock database whose
// every query is slow, logged through newLogger into out.
func slowDB(t *testing.T, out *bytes.Buffer) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := openGorm(postgres.New(postgres.Config{Conn: sqlDB}), newLogger(log.New(out, "", 0), time.Nanosecond))
	require.NoError(t, err)
	return db, mock
}

func TestLogger_ASlowQueryWritesNoValues(t *testing.T) {
	var out bytes.Buffer
	db, mock := slowDB(t, &out)
	mock.ExpectQuery(`SELECT`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	var ids []int
	require.NoError(t, db.Raw(`SELECT id FROM customers WHERE email = ? AND name = ?`, "jan@example.com", "Jan Voorbeeld").Scan(&ids).Error)

	logged := out.String()
	assert.Contains(t, logged, "SLOW SQL")
	assert.Contains(t, logged, "email = $1 AND name = $2", "the statement, with its placeholders")
	assert.NotContains(t, logged, "jan@example.com")
	assert.NotContains(t, logged, "Voorbeeld")
}

func TestLogger_ALongStatementIsCut(t *testing.T) {
	var out bytes.Buffer
	db, mock := slowDB(t, &out)
	mock.ExpectQuery(`SELECT`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	ids := make([]string, 10000)
	for i := range ids {
		ids[i] = fmt.Sprintf("00000000-0000-0000-0000-%012d", i)
	}

	var rows []string
	require.NoError(t, db.Raw(`SELECT id FROM invoice_lines WHERE invoice_id IN ?`, ids).Find(&rows).Error)

	logged := out.String()
	assert.LessOrEqual(t, len(logged), maxLogged+100, "a few KB, not the whole statement")
	assert.Contains(t, logged, "SELECT id FROM invoice_lines WHERE invoice_id IN ($1,$2")
	assert.True(t, strings.Contains(logged, "bytes cut"), "says it was cut: %s", logged[len(logged)-200:])
}

func TestLogger_AnErrorIsLoggedWithoutValuesToo(t *testing.T) {
	var out bytes.Buffer
	db, mock := slowDB(t, &out)
	mock.ExpectExec(`UPDATE`).WillReturnError(fmt.Errorf("boom"))

	err := db.Exec(`UPDATE customers SET email = ? WHERE id = ?`, "piet@example.com", 7).Error

	require.Error(t, err)
	assert.Contains(t, out.String(), "boom")
	assert.NotContains(t, out.String(), "piet@example.com")
}

func TestLogger_FindWritesNoValues(t *testing.T) {
	var out bytes.Buffer
	db, mock := slowDB(t, &out)
	mock.ExpectQuery(`SELECT`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	var rows []struct{ ID int }
	require.NoError(t, db.Table("customers").Where("email = ?", "jan@example.com").Find(&rows).Error)

	assert.Contains(t, out.String(), "email = $1")
	assert.NotContains(t, out.String(), "jan@example.com")
	assert.Contains(t, out.String(), "logger_test.go", "the caller's line, as before")
}
