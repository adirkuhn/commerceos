package oms_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/oms"
)

func TestStockedLines_leavesOutFreeLines(t *testing.T) {
	sku := "sku-1"
	lines := []oms.SalesOrderLineItem{
		{ID: "a", SKUID: &sku},
		{ID: "b", Name: "Installation", FreeLine: true},
		{ID: "c", Name: "Unmatched channel item"},
	}

	got := oms.StockedLines(lines)

	assert.Equal(t, []string{"a", "c"}, []string{got[0].ID, got[1].ID}, "an unmatched line still needs picking")
	assert.Len(t, got, 2)
}
