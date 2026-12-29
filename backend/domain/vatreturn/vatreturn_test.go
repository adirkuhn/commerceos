package vatreturn_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
)

func day(s string) time.Time {
	t, _ := time.Parse(time.DateOnly, s)
	return t
}

func TestCompute_sales_report_credit_turnover_and_vat_owed(t *testing.T) {
	r := vatreturn.Compute([]vatreturn.Row{
		{Boxes: []string{"1a"}, Kind: vat.Sales, Side: vatreturn.Base, AmountMinor: -10000},
		{Boxes: []string{"1a"}, Kind: vat.Sales, Side: vatreturn.Payable, AmountMinor: -2100},
		{Boxes: []string{"3b"}, Kind: vat.Sales, Side: vatreturn.Base, AmountMinor: -5000},
	})
	assert.Equal(t, vatreturn.Amounts{Turnover: 10000, VAT: 2100}, r[vatreturn.Box1a])
	assert.Equal(t, vatreturn.Amounts{Turnover: 5000}, r[vatreturn.Box3b])
}

func TestCompute_reverse_charge_purchase_is_owed_and_reclaimed(t *testing.T) {
	boxes := []string{"4b", "5b"}
	r := vatreturn.Compute([]vatreturn.Row{
		{Boxes: boxes, Kind: vat.Purchase, Side: vatreturn.Base, AmountMinor: 20000},
		{Boxes: boxes, Kind: vat.Purchase, Side: vatreturn.Input, AmountMinor: 4200},
		{Boxes: boxes, Kind: vat.Purchase, Side: vatreturn.Payable, AmountMinor: -4200},
		{Boxes: []string{"5b"}, Kind: vat.Purchase, Side: vatreturn.Input, AmountMinor: 900},
		{Boxes: []string{"5b"}, Kind: vat.Purchase, Side: vatreturn.Base, AmountMinor: 10000},
	})
	assert.Equal(t, vatreturn.Amounts{Turnover: 20000, VAT: 4200}, r[vatreturn.Box4b])
	assert.Equal(t, vatreturn.Amounts{VAT: 5100}, r[vatreturn.Box5b])
}

func TestCompute_credit_note_lowers_the_box(t *testing.T) {
	r := vatreturn.Compute([]vatreturn.Row{
		{Boxes: []string{"1b"}, Kind: vat.Sales, Side: vatreturn.Base, AmountMinor: -10000},
		{Boxes: []string{"1b"}, Kind: vat.Sales, Side: vatreturn.Base, AmountMinor: 2500},
	})
	assert.Equal(t, int64(7500), r[vatreturn.Box1b].Turnover)
}

// A supplier's credit note is booked with its purchase VAT credited: it
// takes the VAT to reclaim down, below zero when it stands alone.
func TestCompute_supplier_credit_note_lowers_the_vat_to_reclaim(t *testing.T) {
	r := vatreturn.Compute([]vatreturn.Row{
		{Boxes: []string{"5b"}, Kind: vat.Purchase, Side: vatreturn.Base, AmountMinor: -50000},
		{Boxes: []string{"5b"}, Kind: vat.Purchase, Side: vatreturn.Input, AmountMinor: -10500},
	})
	assert.Equal(t, vatreturn.Amounts{VAT: -10500}, r[vatreturn.Box5b])
	assert.Equal(t, int64(105), r.Round().Payable(), "less to reclaim is more to pay")
}

func TestRound_in_the_shops_favour(t *testing.T) {
	w := vatreturn.Return{
		vatreturn.Box1a: {Turnover: 1234599, VAT: 259266},
		vatreturn.Box5b: {VAT: 10001},
		vatreturn.Box1b: {Turnover: -1050, VAT: -150},
	}.Round()
	assert.Equal(t, vatreturn.Amounts{Turnover: 12345, VAT: 2592}, w[vatreturn.Box1a])
	assert.Equal(t, int64(101), w[vatreturn.Box5b].VAT)
	assert.Equal(t, vatreturn.Amounts{Turnover: -10, VAT: -2}, w[vatreturn.Box1b])
	assert.Equal(t, int64(2590), w.Owed())
	assert.Equal(t, int64(2489), w.Payable())
}

func TestNeedsSuppletie_above_1000_euros_either_way(t *testing.T) {
	assert.False(t, vatreturn.Whole{vatreturn.Box1a: {VAT: 1000}}.NeedsSuppletie())
	assert.True(t, vatreturn.Whole{vatreturn.Box1a: {VAT: 1001}}.NeedsSuppletie())
	assert.True(t, vatreturn.Whole{vatreturn.Box5b: {VAT: 1001}}.NeedsSuppletie())
}

func TestCanFile(t *testing.T) {
	filed := &vatreturn.Filing{}
	ps := []vatreturn.Period{
		{ID: "q1", Start: day("2026-01-01"), End: day("2026-03-31"), Filed: filed},
		{ID: "q2", Start: day("2026-04-01"), End: day("2026-06-30")},
		{ID: "q3", Start: day("2026-07-01"), End: day("2026-09-30")},
	}
	assert.NoError(t, vatreturn.CanFile(ps, "q2", day("2026-07-01")))
	assert.ErrorIs(t, vatreturn.CanFile(ps, "q2", day("2026-06-30")), vatreturn.ErrPeriodNotOver)
	assert.ErrorIs(t, vatreturn.CanFile(ps, "q1", day("2026-07-01")), vatreturn.ErrAlreadyFiled)
	assert.ErrorIs(t, vatreturn.CanFile(ps, "q3", day("2026-10-01")), vatreturn.ErrEarlierOpen)
	assert.ErrorIs(t, vatreturn.CanFile(ps, "x", day("2026-10-01")), vatreturn.ErrPeriodNotFound)
}

func TestFiledElsewhere_marks_through_the_chosen_period_oldest_first(t *testing.T) {
	filed := &vatreturn.Filing{}
	ps := []vatreturn.Period{
		{ID: "q4", Start: day("2025-10-01"), End: day("2025-12-31"), Filed: filed},
		{ID: "q1", Start: day("2026-01-01"), End: day("2026-03-31")},
		{ID: "q2", Start: day("2026-04-01"), End: day("2026-06-30")},
		{ID: "q3", Start: day("2026-07-01"), End: day("2026-09-30")},
	}
	got, err := vatreturn.FiledElsewhere(ps, "q2", day("2026-07-01"))
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "q1", got[0].ID)
	assert.Equal(t, "q2", got[1].ID)

	_, err = vatreturn.FiledElsewhere(ps, "q3", day("2026-09-30"))
	assert.ErrorIs(t, err, vatreturn.ErrPeriodNotOver)
	_, err = vatreturn.FiledElsewhere(ps, "q4", day("2026-10-01"))
	assert.ErrorIs(t, err, vatreturn.ErrAlreadyFiled)
	_, err = vatreturn.FiledElsewhere(ps, "x", day("2026-10-01"))
	assert.ErrorIs(t, err, vatreturn.ErrPeriodNotFound)
}

func TestSelfAssessed(t *testing.T) {
	assert.True(t, vatreturn.SelfAssessed([]string{"2a", "5b"}))
	assert.True(t, vatreturn.SelfAssessed([]string{"4a", "5b"}))
	assert.False(t, vatreturn.SelfAssessed([]string{"5b"}))
	assert.False(t, vatreturn.SelfAssessed(nil))
}

func TestICP_groups_per_vat_number_goods_and_services_apart(t *testing.T) {
	lines, missing := vatreturn.ICP([]vatreturn.ICPRow{
		{Country: "DE", VATNumber: "de 123 456 789", AmountMinor: 100050, EntryID: "e1"},
		{Country: "DE", VATNumber: "DE123456789", Services: true, AmountMinor: 20000, EntryID: "e2"},
		{Country: "BE", VATNumber: "BE0123456789", AmountMinor: 5000, EntryID: "e3"},
		{Country: "FR", VATNumber: "", AmountMinor: 7000, EntryID: "e4", Description: "2026-0004"},
	})
	require.Len(t, lines, 2)
	assert.Equal(t, vatreturn.ICPLine{Country: "BE", VATNumber: "BE0123456789", Goods: 50}, lines[0])
	assert.Equal(t, vatreturn.ICPLine{Country: "DE", VATNumber: "DE123456789", Goods: 1000, Services: 200}, lines[1])
	require.Len(t, missing, 1)
	assert.Equal(t, "e4", missing[0].EntryID)
}

func TestThreshold(t *testing.T) {
	assert.Equal(t, vatreturn.ThresholdBelow, vatreturn.ThresholdOf(2026, 799_999).Status)
	assert.Equal(t, vatreturn.ThresholdNear, vatreturn.ThresholdOf(2026, 800_000).Status)
	assert.Equal(t, vatreturn.ThresholdNear, vatreturn.ThresholdOf(2026, 1_000_000).Status)
	assert.Equal(t, vatreturn.ThresholdOver, vatreturn.ThresholdOf(2026, 1_000_001).Status)
	below := vatreturn.ThresholdOf(2026, 0)
	over := vatreturn.ThresholdOf(2025, 2_000_000)
	assert.False(t, vatreturn.OSSActive(false, below, below))
	assert.True(t, vatreturn.OSSActive(true, below, below))
	assert.True(t, vatreturn.OSSActive(false, below, over))
}

func TestOSS_sums_per_country_and_rate(t *testing.T) {
	lines := vatreturn.OSS([]vatreturn.OSSRow{
		{Country: "DE", RateBasisPoints: 1900, Side: vatreturn.Base, AmountMinor: -10000},
		{Country: "DE", RateBasisPoints: 1900, Side: vatreturn.Payable, AmountMinor: -1900},
		{Country: "DE", RateBasisPoints: 700, Side: vatreturn.Base, AmountMinor: -1000},
		{Country: "BE", RateBasisPoints: 2100, Side: vatreturn.Base, AmountMinor: -500},
	})
	require.Len(t, lines, 3)
	assert.Equal(t, "BE", lines[0].Country)
	assert.Equal(t, vatreturn.OSSLine{Country: "DE", RateBasisPoints: 1900, BaseMinor: 10000, VATMinor: 1900}, lines[1])
	assert.Equal(t, 700, lines[2].RateBasisPoints)
}

func TestQuarter(t *testing.T) {
	s, e := vatreturn.Quarter(day("2026-05-17"))
	assert.Equal(t, day("2026-04-01"), s)
	assert.Equal(t, day("2026-06-30"), e)
	_, _, err := vatreturn.ParseQuarter(day("2026-05-01"))
	assert.ErrorIs(t, err, vatreturn.ErrInvalidQuarter)
}

func TestBoxSides(t *testing.T) {
	assert.Equal(t, []vatreturn.Side{vatreturn.Base, vatreturn.Payable}, vatreturn.Box1a.Sides())
	assert.Equal(t, []vatreturn.Side{vatreturn.Base}, vatreturn.Box1e.Sides())
	assert.Equal(t, []vatreturn.Side{vatreturn.Input}, vatreturn.Box5b.Sides())
}

func TestBoxCounts(t *testing.T) {
	assert.True(t, vatreturn.Box5b.Counts(vatreturn.Input))
	assert.False(t, vatreturn.Box5b.Counts(vatreturn.Base))
	assert.True(t, vatreturn.Box1a.Counts(vatreturn.Payable))
	assert.False(t, vatreturn.Box3b.Counts(vatreturn.Payable))
	assert.True(t, vatreturn.Box3b.Counts(vatreturn.Base))
	assert.False(t, vatreturn.Box1a.Counts(vatreturn.Input))
}
