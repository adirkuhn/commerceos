package oms_test

import (
	"testing"

	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/stretchr/testify/assert"
)

func itemsLine(id, name string, qty, total int64) oms.SalesOrderLineItem {
	return oms.SalesOrderLineItem{ID: id, Name: name, Quantity: qty, TotalMinorUnits: total, TotalIncludesTax: true}
}

func change(action oms.ChangeAction, lineID string, qty int64) oms.StagedChange {
	c := oms.StagedChange{ID: string(action) + "-" + lineID, Action: action, Quantity: qty, SKUID: "sku-new"}
	if lineID != "" {
		c.LineItemID = &lineID
	}
	return c
}

func namer(id string) string {
	return map[string]string{"sku-new": "Cheese bread 1kg", "sku-extra": "Sample sachet"}[id]
}

var itemsLines = []oms.SalesOrderLineItem{itemsLine("li-1", "Cheese bread 400g", 2, 1000), itemsLine("li-2", "Guava paste", 3, 900)}

func TestSummarizeItemsChanged_refundOnlyIsRefund(t *testing.T) {
	r1 := change(oms.ChangeRefund, "li-1", 1)
	r1.Reason = "no stock"
	r2 := change(oms.ChangeRefund, "li-1", 1)
	r2.ID = "refund-2"

	got := oms.SummarizeItemsChanged([]oms.StagedChange{r1, r2}, itemsLines, nil, namer, nil)

	assert.Equal(t, oms.ItemsChangeRefund, got.Kind())
	assert.Equal(t, []oms.RefundedItem{{LineItemID: "li-1", Name: "Cheese bread 400g", Quantity: 2, AmountMinorUnits: 1000, Reason: "no stock"}}, got.Refunded,
		"two refunds of one line are listed once")
	assert.Equal(t, int64(1000), got.RefundTotal())
}

func TestSummarizeItemsChanged_replacementOnlyIsReplacement(t *testing.T) {
	s := change(oms.ChangeSubstitute, "li-2", 2)
	covered := int64(3)
	s.OriginalQtyCovered = &covered

	got := oms.SummarizeItemsChanged([]oms.StagedChange{s}, itemsLines, nil, namer, nil)

	assert.Equal(t, oms.ItemsChangeReplacement, got.Kind())
	assert.Equal(t, []oms.ReplacedItem{{LineItemID: "li-2", OriginalName: "Guava paste", OriginalQuantity: 3, NewSKUID: "sku-new", NewName: "Cheese bread 1kg", NewQuantity: 2}}, got.Replaced)
}

func TestSummarizeItemsChanged_refundAndReplacementIsBoth(t *testing.T) {
	got := oms.SummarizeItemsChanged([]oms.StagedChange{change(oms.ChangeRefund, "li-1", 1), change(oms.ChangeSubstitute, "li-2", 1)}, itemsLines, nil, namer, nil)
	assert.Equal(t, oms.ItemsChangeBoth, got.Kind())
}

func TestSummarizeItemsChanged_shipWithoutIsNoReplacement(t *testing.T) {
	stored := change(oms.ChangeSubstitute, "li-2", 1)
	stored.ShippedWithout = true
	decided := change(oms.ChangeSubstitute, "li-1", 1)

	got := oms.SummarizeItemsChanged([]oms.StagedChange{stored, decided}, itemsLines,
		func(id string) bool { return id == decided.ID }, namer, nil)

	assert.Empty(t, got.Replaced)
	assert.Equal(t, oms.ItemsChangeNone, got.Kind(), "a replacement shipped without never replaced anything")
}

func TestSummarizeItemsChanged_extrasAloneNeedNoMessageButAreListed(t *testing.T) {
	free := change(oms.ChangeFreebie, "", 1)
	free.SKUID = "sku-extra"
	charged := change(oms.ChangeNewItem, "", 2)
	charged.Reason = "Gift box"
	gone := change(oms.ChangeFreebie, "", 1)
	gone.ID, gone.ShippedWithout = "gone", true

	got := oms.SummarizeItemsChanged([]oms.StagedChange{free, charged, gone}, itemsLines, nil, namer, nil)

	assert.Equal(t, oms.ItemsChangeNone, got.Kind())
	assert.Equal(t, []oms.ExtraItem{{Name: "Sample sachet", Quantity: 1, Free: true}, {Name: "Gift box", Quantity: 2}}, got.Extras)
}

func TestSummarizeItemsChanged_unknownLineIsSkipped(t *testing.T) {
	got := oms.SummarizeItemsChanged([]oms.StagedChange{change(oms.ChangeRefund, "li-gone", 1)}, itemsLines, nil, namer, nil)
	assert.Equal(t, oms.ItemsChangeNone, got.Kind())
}

// #335: the item added with a price shows its price and comes off the
// refund the customer is told about.
func TestSummarizeItemsChanged_addedWithAPriceComesOffTheRefund(t *testing.T) {
	refund := change(oms.ChangeRefund, "li-1", 2)
	price := int64(799)
	added := change(oms.ChangeNewItem, "", 1)
	added.Reason, added.PriceMinorUnits = "Guava jam", &price
	free := change(oms.ChangeFreebie, "", 1)
	free.ID, free.SKUID = "free", "sku-extra"

	got := oms.SummarizeItemsChanged([]oms.StagedChange{refund, added, free}, itemsLines, nil, namer, nil)

	assert.Equal(t, int64(1000), got.Refunded[0].AmountMinorUnits, "the refunded item's own value")
	assert.Equal(t, []oms.ExtraItem{{Name: "Guava jam", Quantity: 1, UnitPriceMinor: 799, AmountMinor: 799}, {Name: "Sample sachet", Quantity: 1, Free: true}}, got.Extras)
	assert.Equal(t, int64(201), got.RefundTotal())
	assert.Equal(t, int64(799), got.Money.AddedMinor)
}
