package owners_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/owners"
)

func TestSplitCheck(t *testing.T) {
	active := []string{"a", "b"}
	ok := owners.Split{Shares: []owners.Share{{PartnerID: "a", ShareBasisPoints: 6000}, {PartnerID: "b", ShareBasisPoints: 4000}}}
	require.NoError(t, ok.Check(active))

	short := owners.Split{Shares: []owners.Share{{PartnerID: "a", ShareBasisPoints: 6000}, {PartnerID: "b", ShareBasisPoints: 3000}}}
	assert.ErrorIs(t, short.Check(active), owners.ErrSplitNotWhole)

	missing := owners.Split{Shares: []owners.Share{{PartnerID: "a", ShareBasisPoints: 10000}}}
	assert.ErrorIs(t, missing.Check(active), owners.ErrSplitPartners)

	stranger := owners.Split{Shares: []owners.Share{{PartnerID: "a", ShareBasisPoints: 5000}, {PartnerID: "x", ShareBasisPoints: 5000}}}
	assert.ErrorIs(t, stranger.Check(active), owners.ErrSplitPartners)

	twice := owners.Split{Shares: []owners.Share{{PartnerID: "a", ShareBasisPoints: 5000}, {PartnerID: "a", ShareBasisPoints: 5000}}}
	assert.ErrorIs(t, twice.Check([]string{"a"}), owners.ErrSplitPartners)

	negative := owners.Split{Shares: []owners.Share{{PartnerID: "a", ShareBasisPoints: 10000, LabourFeeMinor: -1}}}
	assert.ErrorIs(t, negative.Check([]string{"a"}), owners.ErrSplitNegative)

	assert.ErrorIs(t, owners.Split{}.Check([]string{"a"}), owners.ErrSplitPartners)
}

func TestDistribute_fee_then_interest_then_shares(t *testing.T) {
	s := owners.Split{Shares: []owners.Share{
		{PartnerID: "a", LabourFeeMinor: 2_000_000, InterestBasisPoints: 500, ShareBasisPoints: 5000},
		{PartnerID: "b", LabourFeeMinor: 1_000_000, ShareBasisPoints: 5000},
	}}
	// Profit 50,000.00; a's capital at the start 10,000.00 earns 5%.
	got := s.Distribute(5_000_000, map[string]int64{"a": 1_000_000, "b": 400_000})
	assert.Equal(t, []owners.Allocation{
		{PartnerID: "a", LabourFeeMinor: 2_000_000, InterestMinor: 50_000, ShareMinor: 975_000, TotalMinor: 3_025_000},
		{PartnerID: "b", LabourFeeMinor: 1_000_000, ShareMinor: 975_000, TotalMinor: 1_975_000},
	}, got)
}

func TestDistribute_a_loss_and_negative_capital(t *testing.T) {
	s := owners.Split{Shares: []owners.Share{
		{PartnerID: "a", LabourFeeMinor: 100_000, InterestBasisPoints: 500, ShareBasisPoints: 5000},
		{PartnerID: "b", ShareBasisPoints: 5000},
	}}
	// A loss still pays the fee; the rest is shared. No interest on a negative capital.
	got := s.Distribute(-200_000, map[string]int64{"a": -50_000})
	assert.Equal(t, int64(0), got[0].InterestMinor)
	assert.Equal(t, int64(-150_000), got[0].ShareMinor)
	assert.Equal(t, int64(-50_000), got[0].TotalMinor)
	assert.Equal(t, int64(-150_000), got[1].TotalMinor)
}

func TestDistribute_rounds_to_the_cent_and_adds_up(t *testing.T) {
	s := owners.Split{Shares: []owners.Share{
		{PartnerID: "a", ShareBasisPoints: 3333}, {PartnerID: "b", ShareBasisPoints: 3333}, {PartnerID: "c", ShareBasisPoints: 3334},
	}}
	for _, result := range []int64{100, 101, -101, 1, 0, 9_999_999} {
		got := s.Distribute(result, nil)
		var sum int64
		for _, a := range got {
			sum += a.TotalMinor
		}
		assert.Equal(t, result, sum, "result %d", result)
	}
	// 1.00 over 33.33/33.33/33.34: the cent left goes to the largest remainder.
	got := s.Distribute(100, nil)
	assert.Equal(t, []int64{33, 33, 34}, []int64{got[0].TotalMinor, got[1].TotalMinor, got[2].TotalMinor})
}
