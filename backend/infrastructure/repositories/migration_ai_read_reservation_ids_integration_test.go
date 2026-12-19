//go:build integration

package repositories_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 20261219220000 keeps each reserved AI read with its own id
// (#232): the reservations counted so far move into
// ai_read_reservations, one per read reserved, with the time kept, and
// the old count is cleared. A recognition with none keeps an empty list.
func TestMigrationAIReadReservationIDs_Integration(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	tid, _ := newTestTenant()
	mig := newMigrator(t, dsn)
	mig.DownTo(20261219219999)

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	doc := func(reads, reserved int, at *time.Time) string {
		var id string
		require.NoError(t, db.Raw(`INSERT INTO incoming_documents (tenant_id, kind, currency) VALUES (?, 'receipt', 'EUR') RETURNING id`, tid).Scan(&id).Error)
		exec(`INSERT INTO incoming_recognitions (document_id, tenant_id, status, ai_reads, ai_reads_reserved, ai_read_reserved_at)
			VALUES (?, ?, 'pending', ?, ?, ?)`, id, tid, reads, reserved, at)
		return id
	}
	at := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	two := doc(3, 2, &at)
	none := doc(1, 0, nil)

	mig.UpTo(20261219220000)
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)

	type reservation struct {
		ID string    `json:"id"`
		At time.Time `json:"at"`
	}
	read := func(id string) (reads, reserved int, reservedAt *time.Time, list []reservation) {
		var raw []byte
		require.NoError(t, db.Raw(`SELECT ai_reads, ai_reads_reserved, ai_read_reserved_at, ai_read_reservations FROM incoming_recognitions WHERE document_id = ?`, id).
			Row().Scan(&reads, &reserved, &reservedAt, &raw))
		require.NoError(t, json.Unmarshal(raw, &list))
		return
	}
	reads, reserved, reservedAt, list := read(two)
	assert.Equal(t, 3, reads, "the reads stay counted")
	assert.Zero(t, reserved)
	assert.Nil(t, reservedAt)
	require.Len(t, list, 2, "one reservation per read reserved")
	assert.NotEqual(t, list[0].ID, list[1].ID, "each its own id")
	for _, r := range list {
		assert.NotEmpty(t, r.ID)
		assert.True(t, at.Equal(r.At), "taken when the newest was: given back no earlier than before")
	}

	reads, _, _, list = read(none)
	assert.Equal(t, 1, reads)
	assert.Empty(t, list)
}
