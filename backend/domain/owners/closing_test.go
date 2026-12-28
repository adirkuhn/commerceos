package owners_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/owners"
)

func TestClosingLines(t *testing.T) {
	partners := []owners.Partner{
		{ID: "a", Name: "Anna", CapitalAccountID: "cap-a", DepositsAccountID: "dep-a", WithdrawalsAccountID: "wd-a"},
		{ID: "b", Name: "Bo", CapitalAccountID: "cap-b", DepositsAccountID: "dep-b", WithdrawalsAccountID: "wd-b"},
	}
	alloc := []owners.Allocation{{PartnerID: "a", TotalMinor: 3_000}, {PartnerID: "b", TotalMinor: 2_000}}
	// Credit balances negative: Anna put in 500, took out 1,200; Bo nothing.
	private := map[string]int64{"dep-a": -500, "wd-a": 1_200}

	got := owners.ClosingLines("result", partners, alloc, private)

	assert.Equal(t, []journal.Line{
		{AccountID: "result", AmountMinor: 5_000, Description: "Profit split"},
		{AccountID: "cap-a", AmountMinor: -3_000, Description: "Profit share Anna"},
		{AccountID: "dep-a", AmountMinor: 500, Description: "Private deposits Anna to capital"},
		{AccountID: "cap-a", AmountMinor: -500, Description: "Private deposits Anna to capital"},
		{AccountID: "wd-a", AmountMinor: -1_200, Description: "Private withdrawals Anna to capital"},
		{AccountID: "cap-a", AmountMinor: 1_200, Description: "Private withdrawals Anna to capital"},
		{AccountID: "cap-b", AmountMinor: -2_000, Description: "Profit share Bo"},
	}, got)
	var sum int64
	for _, l := range got {
		sum += l.AmountMinor
	}
	assert.Zero(t, sum)
}

func TestClosingLines_nothing_to_move(t *testing.T) {
	partners := []owners.Partner{{ID: "a", Name: "Anna", CapitalAccountID: "cap-a"}}
	assert.Empty(t, owners.ClosingLines("result", partners, []owners.Allocation{{PartnerID: "a"}}, nil))
}
