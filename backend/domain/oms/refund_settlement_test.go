package oms

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func refundChange(id, line string, qty int64, at int) StagedChange {
	return StagedChange{ID: id, LineItemID: &line, Action: ChangeRefund, Quantity: qty, ScannedAt: time.Unix(int64(at), 0)}
}

func addedChange(id string, action ChangeAction, qty, price int64, at int) StagedChange {
	return StagedChange{ID: id, SKUID: "sku-" + id, Action: action, Quantity: qty, PriceMinorUnits: &price, ScannedAt: time.Unix(int64(at), 0)}
}

// incl is an added item's amount with VAT: here the unit price times the
// quantity, as a shop whose prices include VAT prices it.
func incl(c StagedChange) int64 { return *c.PriceMinorUnits * c.Quantity }

var lineA = SalesOrderLineItem{ID: "a", Quantity: 3, TotalMinorUnits: 1041, TotalIncludesTax: true}
var lineB = SalesOrderLineItem{ID: "b", Quantity: 1, TotalMinorUnits: 500, TotalIncludesTax: true}

func TestSettle_the_reported_order(t *testing.T) {
	// Refunded 3 × A (10.41), added 1 × B at 7.99: 2.42 to pay back.
	changes := []StagedChange{refundChange("r1", "a", 3, 1), addedChange("n1", ChangeNewItem, 1, 799, 2)}
	s := Settle(changes, []SalesOrderLineItem{lineA}, nil, incl)
	assert.Equal(t, Settlement{RefundedMinor: 1041, AddedMinor: 799, ToPayBackMinor: 242, PerRefund: map[string]RefundShare{"r1": {GoodsMinor: 1041, PayMinor: 242}}}, s)
}

func TestSettle_free_and_shipped_without_items_change_nothing(t *testing.T) {
	changes := []StagedChange{refundChange("r1", "a", 3, 1), addedChange("f1", ChangeFreebie, 1, 0, 2),
		addedChange("n1", ChangeNewItem, 1, 799, 3), addedChange("n2", ChangeNewItem, 1, 100, 4)}
	changes[3].ShippedWithout = true
	without := func(id string) bool { return id == "n1" }
	s := Settle(changes, []SalesOrderLineItem{lineA}, without, incl)
	assert.Equal(t, int64(0), s.AddedMinor)
	assert.Equal(t, int64(1041), s.PerRefund["r1"].PayMinor)
}

func TestSettle_added_as_much_or_more_pays_nothing_back(t *testing.T) {
	same := Settle([]StagedChange{refundChange("r1", "b", 1, 1), addedChange("n1", ChangeNewItem, 1, 500, 2)}, []SalesOrderLineItem{lineB}, nil, incl)
	assert.Equal(t, int64(0), same.ToPayBackMinor)
	assert.Equal(t, int64(0), same.OwedMinor)
	assert.Equal(t, RefundShare{GoodsMinor: 500, PayMinor: 0}, same.PerRefund["r1"])

	more := Settle([]StagedChange{refundChange("r1", "b", 1, 1), addedChange("n1", ChangeNewItem, 2, 399, 2)}, []SalesOrderLineItem{lineB}, nil, incl)
	assert.Equal(t, int64(0), more.ToPayBackMinor)
	assert.Equal(t, int64(298), more.OwedMinor, "the customer still owes the difference")
	assert.Equal(t, int64(0), more.PerRefund["r1"].PayMinor)
}

func TestSettle_divides_the_added_amount_over_the_refunds_to_the_cent(t *testing.T) {
	// 10.41 + 5.00 refunded, 1.00 added: 1.00 split 10.41:5.00 is 0.6755
	// and 0.3245, so 0.68 and 0.32 by the largest remainders.
	changes := []StagedChange{refundChange("r1", "a", 3, 1), refundChange("r2", "b", 1, 2), addedChange("n1", ChangeNewItem, 1, 100, 3)}
	s := Settle(changes, []SalesOrderLineItem{lineA, lineB}, nil, incl)
	assert.Equal(t, RefundShare{GoodsMinor: 1041, PayMinor: 1041 - 68}, s.PerRefund["r1"])
	assert.Equal(t, RefundShare{GoodsMinor: 500, PayMinor: 500 - 32}, s.PerRefund["r2"])
	assert.Equal(t, s.ToPayBackMinor, s.PerRefund["r1"].PayMinor+s.PerRefund["r2"].PayMinor)
	assert.Equal(t, int64(1441), s.ToPayBackMinor)
}

func TestSettle_is_the_same_whatever_the_order_and_on_a_retry(t *testing.T) {
	changes := []StagedChange{refundChange("r1", "a", 1, 1), refundChange("r2", "a", 1, 2), refundChange("r3", "a", 1, 3), addedChange("n1", ChangeNewItem, 1, 100, 4)}
	first := Settle(changes, []SalesOrderLineItem{lineA}, nil, incl)
	// A retry: two refunds already recorded, listed in another order.
	replayed := time.Unix(9, 0)
	retry := []StagedChange{changes[3], changes[2], changes[0], changes[1]}
	retry[2].ReplayedAt, retry[3].ReplayedAt = &replayed, &replayed
	assert.Equal(t, first, Settle(retry, []SalesOrderLineItem{lineA}, nil, incl))
	var sum int64
	for _, sh := range first.PerRefund {
		sum += sh.PayMinor
	}
	assert.Equal(t, int64(1041-100), sum, "subtracted once over all of them")
}

func TestSettle_without_added_items_or_refunds(t *testing.T) {
	s := Settle([]StagedChange{refundChange("r1", "a", 3, 1), refundChange("gone", "x", 1, 2)}, []SalesOrderLineItem{lineA}, nil, incl)
	assert.Equal(t, int64(1041), s.ToPayBackMinor)
	assert.NotContains(t, s.PerRefund, "gone", "a line not on the order is skipped")
	only := Settle([]StagedChange{addedChange("n1", ChangeNewItem, 1, 799, 1)}, nil, nil, incl)
	assert.Equal(t, Settlement{AddedMinor: 799, OwedMinor: 799, PerRefund: map[string]RefundShare{}}, only)
}

func TestRefundGoods(t *testing.T) {
	assert.Equal(t, int64(1041), SalesOrderRefund{AmountMinorUnits: 242, GoodsMinorUnits: 1041}.Goods())
	assert.Equal(t, int64(500), SalesOrderRefund{AmountMinorUnits: 500}.Goods(), "recorded before #335")
	line := "li"
	settled := SalesOrderRefund{LineItemID: &line, State: RefundStatePaid, DispatchState: DispatchSettled, GoodsMinorUnits: 500}
	assert.Equal(t, DispatchSettled, settled.Dispatch())
	assert.False(t, settled.IsOpen())
	assert.NoError(t, settled.CheckCreditable(), "a settled refund still credits its items")
}
