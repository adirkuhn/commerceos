package messagecenter

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
)

// #409 phase 3: the supplier issues email is a Message Center template a
// purchase order sends, its items grouped by kind, each heading once.
func TestSupplierIssuesEmail_IsABuiltInTemplateWithoutARule(t *testing.T) {
	for _, lang := range Languages {
		d := documentDefault(t, DefaultSupplierIssues, lang)
		assert.Equal(t, SentWithPurchaseOrders, d.SentWith)
		assert.Equal(t, CategorySuppliers, d.Template.Category)
		trigger, sentWith, ok := SelfSentEmailFor(DefaultSupplierIssues)
		require.True(t, ok)
		assert.Equal(t, SentWithPurchaseOrders, sentWith)
		assert.False(t, ValidTriggerSubject(trigger), "no rule fires on it")
	}
	assert.True(t, CategorySuppliers.Valid())
}

func supplierData() map[string]any {
	return map[string]any{
		"supplier_name": "Doces", "po_ref": "#1A2B3C4D", "order_date": "20-09-2026", "store_name": "Shop",
		"has_missing": true, "missing_items": []any{
			map[string]any{"quantity": 2, "item": "Box 12", "supplier_code": "B12", "ordered": 10, "received": 8},
			map[string]any{"quantity": 1, "item": "Jar", "ordered": 3, "received": 2},
		},
		"has_damaged": true, "damaged_items": []any{map[string]any{"quantity": 1, "item": "Tin", "reason": "Dented"}},
	}
}

func TestSupplierIssuesEmail_PlainTextGroupsTheItemsByKind(t *testing.T) {
	d := documentDefault(t, DefaultSupplierIssues, locale.English)

	assert.Equal(t, "Problems with purchase order #1A2B3C4D", render(d.Template.Subject, supplierData()))
	assert.Equal(t, `Hello Doces,

We found these problems with purchase order #1A2B3C4D of 20-09-2026:

Missing
- 2 × Box 12 (your code B12) — ordered 10, received 8
- 1 × Jar — ordered 3, received 2

Damaged
- 1 × Tin — Dented

Please send us a credit note or the replacement items.

Kind regards
Shop`, render(d.Template.TextBody, supplierData()))
}

func TestSupplierIssuesEmail_HTMLListsEachKindOnce(t *testing.T) {
	d := documentDefault(t, DefaultSupplierIssues, locale.Dutch)
	data := supplierData()
	delete(data, "supplier_name")

	body := render(d.Template.Body, data)
	assert.Equal(t, 1, strings.Count(body, ">Ontbreekt</p>"))
	assert.Equal(t, 1, strings.Count(body, ">Beschadigd</p>"))
	assert.NotContains(t, body, "Verloren", "no lost items, no heading")
	assert.Contains(t, body, "<li>2 × Box 12 (uw code B12) — besteld 10, ontvangen 8</li>")
	assert.Contains(t, body, ">Beste,</p>", "no name, no name in the greeting")
}
