package statements_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
)

var codes = []vat.Code{
	{ID: "high", Name: "21% sales", Kind: vat.Sales, RateBasisPoints: 2100, Boxes: []string{"1a"}, Position: 1},
	{ID: "pin", Name: "21% purchases", Kind: vat.Purchase, RateBasisPoints: 2100, Boxes: []string{"5b"}, Position: 2},
	{ID: "rc", Name: "Reverse charge EU", Kind: vat.Purchase, RateBasisPoints: 2100, Boxes: []string{"4b", "5b"}, Position: 3},
	{ID: "unused", Name: "9% sales", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{"1b"}, Position: 4},
	{ID: "oss-de", Name: "DE 19%", Kind: vat.Sales, RateBasisPoints: 1900, Country: "DE", Position: 5},
}

var moves = []statements.VATMovement{
	{CodeID: "high", Side: vatreturn.Base, AmountMinor: -10000},
	{CodeID: "high", Side: vatreturn.Payable, AmountMinor: -2100},
	{CodeID: "pin", Side: vatreturn.Base, AmountMinor: 4000},
	{CodeID: "pin", Side: vatreturn.Input, AmountMinor: 840},
	{CodeID: "rc", Side: vatreturn.Base, AmountMinor: 1000},
	{CodeID: "rc", Side: vatreturn.Payable, AmountMinor: -210},
	{CodeID: "rc", Side: vatreturn.Input, AmountMinor: 210},
	{CodeID: "oss-de", Side: vatreturn.Base, AmountMinor: -500},
	{CodeID: "oss-de", Side: vatreturn.Payable, AmountMinor: -95},
	{CodeID: "gone", Side: vatreturn.Base, AmountMinor: 1},
}

func TestNewVATByCode(t *testing.T) {
	got := statements.NewVATByCode(rng("2026-01-01", "2026-03-31"), codes, moves)
	require.Len(t, got.Rows, 4)
	assert.Equal(t, "high", got.Rows[0].Code.ID)
	assert.Equal(t, [3]int64{10000, 2100, 0}, [3]int64{got.Rows[0].Base, got.Rows[0].Owed, got.Rows[0].Reclaim})
	assert.Equal(t, [3]int64{4000, 0, 840}, [3]int64{got.Rows[1].Base, got.Rows[1].Owed, got.Rows[1].Reclaim})
	assert.Equal(t, [3]int64{1000, 210, 210}, [3]int64{got.Rows[2].Base, got.Rows[2].Owed, got.Rows[2].Reclaim})
	assert.Equal(t, "oss-de", got.Rows[3].Code.ID)
	assert.Equal(t, int64(2100+210+95), got.Owed)
	assert.Equal(t, int64(840+210), got.Reclaim)
}

func TestReturnRows_tieToTheReturn(t *testing.T) {
	ret := vatreturn.Compute(statements.ReturnRows(codes, moves))
	assert.Equal(t, vatreturn.Amounts{Turnover: 10000, VAT: 2100}, ret[vatreturn.Box("1a")])
	assert.Equal(t, vatreturn.Amounts{Turnover: 1000, VAT: 210}, ret[vatreturn.Box("4b")])
	assert.Equal(t, int64(840+210), ret[vatreturn.Box("5b")].VAT)
}
