package vat_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/vat"
)

func TestFollowGoods_oneRateTakesItAll(t *testing.T) {
	got := vat.FollowGoods([]vat.GoodsNet{{CodeID: "low", Net: 1000}, {CodeID: "low", Net: 500}}, 695)

	assert.Equal(t, []vat.Share{{CodeID: "low", Amount: 695}}, got)
}

func TestFollowGoods_splitsByGoodsNetPerCode(t *testing.T) {
	// 3/4 of the goods at 9%, 1/4 at 21%.
	got := vat.FollowGoods([]vat.GoodsNet{{CodeID: "low", Net: 3000}, {CodeID: "high", Net: 1000}}, 500)

	assert.Equal(t, []vat.Share{{CodeID: "low", Amount: 375}, {CodeID: "high", Amount: 125}}, got)
}

func TestFollowGoods_remainderGoesToTheLargestShare(t *testing.T) {
	// 1/3 each: 333 + 333 + 333 = 999, the cent left over goes to the
	// largest (the first of equals).
	got := vat.FollowGoods([]vat.GoodsNet{{CodeID: "a", Net: 100}, {CodeID: "b", Net: 100}, {CodeID: "c", Net: 100}}, 1000)
	assert.Equal(t, []vat.Share{{CodeID: "a", Amount: 334}, {CodeID: "b", Amount: 333}, {CodeID: "c", Amount: 333}}, got)

	got = vat.FollowGoods([]vat.GoodsNet{{CodeID: "a", Net: 100}, {CodeID: "b", Net: 200}}, 1000)
	assert.Equal(t, []vat.Share{{CodeID: "a", Amount: 333}, {CodeID: "b", Amount: 667}}, got)
}

func TestFollowGoods_negativeAmountSplitsLikeAPositiveOne(t *testing.T) {
	got := vat.FollowGoods([]vat.GoodsNet{{CodeID: "a", Net: 100}, {CodeID: "b", Net: 200}}, -1000)

	assert.Equal(t, []vat.Share{{CodeID: "a", Amount: -333}, {CodeID: "b", Amount: -667}}, got)
}

func TestFollowGoods_noGoodsNetGivesOneShareWithoutCode(t *testing.T) {
	assert.Equal(t, []vat.Share{{Amount: 495}}, vat.FollowGoods(nil, 495))
	assert.Equal(t, []vat.Share{{Amount: 495}}, vat.FollowGoods([]vat.GoodsNet{{CodeID: "a", Net: 0}}, 495))
	assert.Nil(t, vat.FollowGoods([]vat.GoodsNet{{CodeID: "a", Net: 10}}, 0), "nothing to split")
}

func TestFollowGoods_leavesOutCodesWithNoPositiveNet(t *testing.T) {
	// A refunded/negative goods line does not pull shipping its way.
	got := vat.FollowGoods([]vat.GoodsNet{{CodeID: "a", Net: 1000}, {CodeID: "b", Net: -200}, {CodeID: "a", Net: 0}}, 300)

	assert.Equal(t, []vat.Share{{CodeID: "a", Amount: 300}}, got)
}
