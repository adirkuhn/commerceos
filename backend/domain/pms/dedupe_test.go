package pms

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/dedupe"
)

func TestSKUKey(t *testing.T) {
	assert.Equal(t, "AB12", SKUKey(" ab-1.2 "))
	assert.Equal(t, "", SKUKey("--"))
}

func TestGTINKey(t *testing.T) {
	assert.Equal(t, "04006381333931", GTINKey("4006381333931"))
	assert.Equal(t, "00036000291452", GTINKey("036000291452"), "UPC-A")
	assert.Equal(t, GTINKey("036000291452"), GTINKey("0036000291452"), "UPC-A and its EAN-13")
	assert.Equal(t, "00000096385074", GTINKey("96385074"), "EAN-8")
	assert.Equal(t, "", GTINKey("4006381333932"), "bad check digit")
	assert.Equal(t, "", GTINKey("ABC123"))
	assert.Equal(t, "", GTINKey("00000000"))
	assert.Equal(t, "", GTINKey("12345"))
}

func TestNameKey(t *testing.T) {
	assert.Equal(t, "organichoney500g", NameKey("Organic Honey, 500 g"))
	assert.Equal(t, "", NameKey("A-1"))
}

func TestMatchExistingSKUs(t *testing.T) {
	stored := []StoredSKU{
		{ID: "s1", SKUCode: "HONEY-500"},
		{ID: "s2", SKUCode: "JAM", Barcode: "4006381333931"},
		{ID: "s3", SKUCode: "TEA", Aliases: []string{"036000291452"}},
	}
	got := MatchExistingSKUs([]SKUCandidate{
		{SKUCode: "honey500"},
		{SKUCode: "OTHER", Barcode: "4006381333931"},
		{SKUCode: "", Barcode: "0036000291452"},
		{SKUCode: "NEW", Barcode: "4006381333932"},
	}, stored)
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "s1"}, {Index: 1, ID: "s2"}, {Index: 2, ID: "s3"}}, got)
}

func TestMatchExistingSKUs_ambiguousOrClaimedLinksNothing(t *testing.T) {
	stored := []StoredSKU{{ID: "s1", SKUCode: "A-1"}, {ID: "s2", SKUCode: "A1"}, {ID: "s3", SKUCode: "B"}}
	assert.Empty(t, MatchExistingSKUs([]SKUCandidate{{SKUCode: "a1"}}, stored))
	got := MatchExistingSKUs([]SKUCandidate{{SKUCode: "B"}, {SKUCode: "b"}}, stored)
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "s3"}}, got)
}

func TestSuspectedProducts(t *testing.T) {
	skus := []StoredSKU{
		{ID: "a1", ProductID: "A", ProductName: "Honey 500g", SKUCode: "HONEY-500"},
		{ID: "b1", ProductID: "B", ProductName: "Honey jar", SKUCode: "honey500"},
		{ID: "c1", ProductID: "C", ProductName: "Jam", SKUCode: "JAM-1", Barcode: "4006381333931"},
		{ID: "d1", ProductID: "D", ProductName: "Strawberry jam", SKUCode: "SJ", Aliases: []string{"4006381333931"}},
		{ID: "e1", ProductID: "E", ProductName: "Green tea", SKUCode: "T1"},
		{ID: "f1", ProductID: "F", ProductName: "green-tea", SKUCode: "T2"},
	}
	created := map[string]int{"A": 1, "B": 2, "C": 3, "D": 4, "E": 5, "F": 6}
	got := SuspectedProducts(skus, created)
	require.Len(t, got, 3)
	assert.Equal(t, ProductPair{KeepID: "C", DropID: "D", Reasons: []string{ReasonSameBarcode}, Strong: true}, got[0])
	assert.Equal(t, ProductPair{KeepID: "A", DropID: "B", Reasons: []string{ReasonSameSKU}, Strong: true}, got[1])
	assert.Equal(t, ProductPair{KeepID: "E", DropID: "F", Reasons: []string{ReasonSameName}, Strong: false}, got[2])
}

func TestSuspectedProducts_aFamilyOfNamesIsNoPair(t *testing.T) {
	var skus []StoredSKU
	for i, p := range []string{"A", "B", "C", "D"} {
		skus = append(skus, StoredSKU{ID: p, ProductID: p, ProductName: "T-shirt", SKUCode: string(rune('a' + i))})
	}
	assert.Empty(t, SuspectedProducts(skus, map[string]int{}))
}

func TestSuggestSKUPairs(t *testing.T) {
	source := []SKU{{ID: "s1", SKUCode: "a-1"}, {ID: "s2", SKUCode: "X", Barcode: "4006381333931"}, {ID: "s3", SKUCode: "Q"}}
	target := []SKU{{ID: "t1", SKUCode: "A1"}, {ID: "t2", SKUCode: "Y", Barcode: "04006381333931"}}
	assert.Equal(t, []SKUMergePair{{SourceSKUID: "s1", TargetSKUID: "t1"}, {SourceSKUID: "s2", TargetSKUID: "t2"}}, SuggestSKUPairs(source, target))
}
