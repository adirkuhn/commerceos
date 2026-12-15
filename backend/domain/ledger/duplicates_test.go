package ledger

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSuspectedDuplicates(t *testing.T) {
	chart := []Account{
		{ID: "1", Code: "8000", Name: "Omzet hoog", Type: Revenue, Taxonomy: "WOmzNopOlh"},
		{ID: "2", Code: "8010", Name: "Sales high", Type: Revenue, Taxonomy: "WOmzNopOlh"},
		{ID: "3", Code: "4500", Name: "Kantoorkosten", Type: Expenses},
		{ID: "4", Code: "4510", Name: "kantoor-kosten", Type: Expenses},
		{ID: "5", Code: "1500", Name: "Kantoorkosten", Type: CurrentAssets},
		{ID: "6", Code: "1100", Name: "Bank 1", Type: CurrentAssets, Taxonomy: "BLimBan"},
		{ID: "7", Code: "1110", Name: "Bank 2", Type: CurrentAssets, Taxonomy: "BLimBan"},
		{ID: "8", Code: "1120", Name: "Bank 3", Type: CurrentAssets, Taxonomy: "BLimBan"},
	}
	got := SuspectedDuplicates(chart)
	require.Len(t, got, 2)
	assert.Equal(t, "4500", got[0].A.Code)
	assert.Equal(t, "4510", got[0].B.Code)
	assert.Equal(t, []string{DuplicateSameName}, got[0].Reasons)
	assert.Equal(t, "8000", got[1].A.Code)
	assert.Equal(t, []string{DuplicateSameTaxonomy}, got[1].Reasons)
}
