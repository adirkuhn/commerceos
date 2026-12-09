package statements_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/statements"
)

func day(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

func TestAge_bucketsPerPartyByTheDocumentsAge(t *testing.T) {
	asOf := day(6, 30)
	items := []statements.OpenItem{
		{DocumentID: "i1", Number: "2026-0001", PartyID: "c2", PartyName: "Beispiel GmbH", Date: day(6, 1), Open: 100},  // 29 days
		{DocumentID: "i2", Number: "2026-0002", PartyID: "c1", PartyName: "Jan Voorbeeld", Date: day(5, 31), Open: 200}, // 30
		{DocumentID: "i3", Number: "2026-0003", PartyID: "c1", PartyName: "Jan Voorbeeld", Date: day(5, 30), Open: 300}, // 31
		{DocumentID: "i4", Number: "2026-0004", PartyID: "c1", PartyName: "Jan Voorbeeld", Date: day(4, 1), Open: 400},  // 90
		{DocumentID: "i5", Number: "2026-0005", PartyID: "c1", PartyName: "Jan Voorbeeld", Date: day(3, 31), Open: 500}, // 91
		{DocumentID: "i6", Number: "2026-0006", PartyID: "", PartyName: "", Date: day(6, 30), Open: -50},
	}
	a := statements.Age(asOf, items)

	require.Len(t, a.Parties, 3)
	assert.Equal(t, "", a.Parties[0].Name, "no name sorts first")
	assert.Equal(t, "Beispiel GmbH", a.Parties[1].Name)
	jan := a.Parties[2]
	assert.Equal(t, [statements.Buckets]int64{200, 300, 400, 500}, jan.Buckets)
	assert.Equal(t, int64(1400), jan.Total)
	require.Len(t, jan.Items, 4)
	assert.Equal(t, "i5", jan.Items[0].DocumentID, "oldest first")
	assert.Equal(t, 91, jan.Items[0].Days)
	assert.Equal(t, 3, jan.Items[0].Bucket)
	assert.Equal(t, [statements.Buckets]int64{100 + 200 - 50, 300, 400, 500}, a.Totals)
	assert.Equal(t, int64(1450), a.Total)
}

func TestAge_leavesOutSettledAndFutureDocuments(t *testing.T) {
	a := statements.Age(day(6, 30), []statements.OpenItem{
		{DocumentID: "paid", PartyID: "c1", Date: day(6, 1), Open: 0},
		{DocumentID: "later", PartyID: "c1", Date: day(7, 1), Open: 100},
	})
	assert.Empty(t, a.Parties)
	assert.Zero(t, a.Total)
}
