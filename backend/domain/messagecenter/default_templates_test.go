package messagecenter_test

import (
	"html"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
	mc "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

var allLocales = []locale.Locale{locale.English, locale.Portuguese, locale.Dutch}

func TestDefaultTemplates_catalog(t *testing.T) {
	var keys []string
	for _, d := range mc.DefaultTemplates(locale.English) {
		keys = append(keys, d.Key)
	}
	assert.Equal(t, []string{
		mc.DefaultOrderConfirmation, mc.DefaultOrderStatus,
		mc.DefaultShipmentLabelCreated, mc.DefaultOrderShipped, mc.DefaultShipmentOutForDelivery, mc.DefaultShipmentPickupReady,
		mc.DefaultShipmentDelivered, mc.DefaultShipmentProblem,
		mc.DefaultRefundIssued, mc.DefaultRefundReview,
		mc.DefaultItemRefunded, mc.DefaultItemReplaced, mc.DefaultItemsRefundedReplaced,
		mc.DefaultInvoiceDue, mc.DefaultInvoicePaid, mc.DefaultCreditNote, mc.DefaultInvoiceReminder,
		mc.DefaultQuote, mc.DefaultQuoteOnline, mc.DefaultQuoteSigned, mc.DefaultOrderDocument,
		mc.DefaultSignInLink, mc.DefaultNewsletterConfirmation, mc.DefaultEmailChangeConfirm, mc.DefaultEmailChangedNotice, mc.DefaultWhatsAppLink,
		mc.DefaultSupplierIssues,
		mc.DefaultStaffNotification,
		mc.DefaultProductStockLow, mc.DefaultProductStockOut, mc.DefaultStockCloseToExpiry,
	}, keys)
}

func TestDefaultTemplates_everyDefaultIsAValidTemplateInEveryLanguage(t *testing.T) {
	for _, lang := range allLocales {
		for _, d := range mc.DefaultTemplates(lang) {
			assert.NotEmpty(t, d.Template.Name, "%s %s", d.Key, lang)
			assert.True(t, d.Template.Category.Valid(), "%s %s", d.Key, lang)
			_, known := mc.TriggerFor(d.TriggerSubject)
			assert.True(t, known, "%s %s", d.Key, lang)
			assert.Equal(t, d.SentWith == "", mc.ValidTriggerSubject(d.TriggerSubject), "only a rule's default fires on an event: %s", d.Key)
			assert.Equal(t, d.Key, d.Template.DefaultKey)
			assert.True(t, d.Template.Enabled)
			assert.NoError(t, mc.ValidateContent(d.Template.Channels, d.Template.Body, d.Template.TextBody), "%s %s", d.Key, lang)
			if slices.Contains(d.Template.Channels, messaging.ChannelEmail) {
				assert.NotEmpty(t, d.Template.Subject, "%s %s", d.Key, lang)
			}
			// The team notification's subject is the product name and the
			// notification's own title, which comes translated.
			if lang != locale.English && d.Key != mc.DefaultStaffNotification {
				en, _ := mc.DefaultTemplateFor(d.Key, locale.English)
				assert.NotEqual(t, en.Template.Subject, d.Template.Subject, "translated: %s %s", d.Key, lang)
			}
		}
	}
}

var tokenPattern = regexp.MustCompile(`\{\{[#^/]?\s*([a-z_]+)\s*\}\}|data-each="([a-z_]+)"`)

// Every token a default uses must be a variable its trigger offers, and
// rendering with the trigger's sample data must leave nothing unresolved.
func TestDefaultTemplates_useOnlyTheirTriggersVariables(t *testing.T) {
	for _, lang := range allLocales {
		for _, d := range mc.DefaultTemplates(lang) {
			trigger, ok := mc.TriggerFor(d.TriggerSubject)
			require.True(t, ok, d.Key)
			known := map[string]bool{}
			for _, v := range trigger.Variables() {
				known[v.Name] = true
				for _, f := range v.Fields {
					known[f.Name] = true
				}
			}
			all := d.Template.Subject + d.Template.Body + d.Template.TextBody
			for _, m := range tokenPattern.FindAllStringSubmatch(all, -1) {
				name := m[1] + m[2]
				assert.True(t, known[name], "%s (%s) uses unknown variable %q", d.Key, lang, name)
			}
			data := trigger.SampleData()
			rendered := mc.Render(d.Template.Subject, data, func(s string) string { return s }) +
				mc.Render(d.Template.Body, data, html.EscapeString) +
				mc.Render(d.Template.TextBody, data, func(s string) string { return s })
			assert.NotContains(t, rendered, "{{", "%s (%s)", d.Key, lang)
			assert.NotContains(t, rendered, "data-each", "%s (%s)", d.Key, lang)
		}
	}
}

func TestDefaultTemplates_orderEmailsShowTheOrder(t *testing.T) {
	d, ok := mc.DefaultTemplateFor(mc.DefaultOrderConfirmation, locale.Dutch)
	require.True(t, ok)
	trigger, _ := mc.TriggerFor(d.TriggerSubject)

	body := mc.Render(d.Template.Body, trigger.SampleData(), html.EscapeString)

	for _, want := range []string{"Example Shop", "1001", "Pão de queijo 400g", "€ 14,93", "Kalverstraat 10"} {
		assert.Contains(t, body, want)
	}
}

func TestDefaultTemplateFor_unknownKey(t *testing.T) {
	_, ok := mc.DefaultTemplateFor("nope", locale.English)
	assert.False(t, ok)
}

func TestDefaultTemplates_unsetLanguageIsEnglish(t *testing.T) {
	assert.Equal(t, mc.DefaultTemplates(locale.English), mc.DefaultTemplates(""))
}

func TestDefaultStockExpiry_isTheCatalogDefault(t *testing.T) {
	d, ok := mc.DefaultTemplateFor(mc.DefaultStockCloseToExpiry, locale.Portuguese)
	require.True(t, ok)
	stock := mc.DefaultStockExpiry(locale.Portuguese).Template
	assert.Equal(t, stock.Text(), d.Template.Text())
	assert.Equal(t, stock.Name, d.Template.Name)
	assert.Equal(t, stock.Channels, d.Template.Channels)
}

// Every built-in comes with its words in all three languages: its own in
// the shop's, the others as translations -- each the built-in text of that
// language (#297 part 4).
func TestDefaultTemplates_comeInEveryLanguage(t *testing.T) {
	for _, shop := range allLocales {
		for _, d := range mc.DefaultTemplates(shop) {
			assert.Equal(t, shop, d.Template.TextLanguage, d.Key)
			assert.Empty(t, d.Template.Missing(shop), "%s in a %s shop", d.Key, shop)
			builtIn := mc.DefaultTexts(d.Key)
			for _, l := range allLocales {
				text, ok := d.Template.TextIn(l, shop)
				require.True(t, ok, "%s %s", d.Key, l)
				assert.Equal(t, builtIn[l], text, "%s %s", d.Key, l)
			}
		}
	}
	nl := mc.DefaultTexts(mc.DefaultItemRefunded)[locale.Dutch]
	pt := mc.DefaultTexts(mc.DefaultItemRefunded)[locale.Portuguese]
	assert.NotEqual(t, nl.Subject, pt.Subject)
}

func TestDefaultTemplates_eachHasADescriptionAndAnEnabledEmailRule(t *testing.T) {
	for _, lang := range allLocales {
		for _, d := range mc.DefaultTemplates(lang) {
			assert.NotEmpty(t, d.Description, "%s %s", d.Key, lang)
			if d.SentWith != "" {
				assert.Equal(t, mc.AutomationRule{}, d.Rule, "sent by the documents, no rule: %s", d.Key)
				continue
			}
			assert.Equal(t, d.TriggerSubject, d.Rule.TriggerSubject, d.Key)
			assert.Equal(t, d.Template.Name, d.Rule.Name, d.Key)
			if d.TriggerSubject == mc.TriggerShipmentStage {
				continue // see TestDefaultTemplates_parcelMessages
			}
			assert.True(t, d.Rule.Enabled, d.Key)
			require.NotNil(t, d.Rule.ChannelOverride, d.Key)
			assert.Equal(t, messaging.ChannelEmail, *d.Rule.ChannelOverride, "seeded rules send email only (%s)", d.Key)
			for _, c := range d.Rule.Conditions {
				assert.True(t, c.Field != "" && c.Operator.Valid(), d.Key)
			}
		}
	}
}

// Marketplaces email their own customers: default customer rules skip
// their orders so nobody gets two emails.
func TestDefaultTemplates_customerRulesSkipMarketplaceOrders(t *testing.T) {
	for _, d := range mc.DefaultTemplates(locale.English) {
		if d.TriggerSubject == mc.TriggerItemsChanged || d.TriggerSubject == mc.TriggerShipmentStage || refundDefaults[d.Key] || d.SentWith != "" {
			continue // see TestDefaultTemplates_packingChangesReachEveryChannel, TestDefaultTemplates_parcelMessages, TestDefaultTemplates_refundMessages
		}
		if mc.AudienceFor(d.TriggerSubject).Kind != mc.AudienceCustomer {
			assert.Empty(t, d.Rule.Conditions, d.Key)
			continue
		}
		trigger, _ := mc.TriggerFor(d.TriggerSubject)
		data := trigger.SampleData()
		data["status_code"] = float64(3)
		for source, want := range map[string]bool{"internal": true, "pos": true, "woocommerce": false, "bol": false} {
			data["order_source"] = source
			assert.Equal(t, want, d.Rule.Matches(data), "%s from %s", d.Key, source)
		}
	}
}

var parcelDefaults = map[string]string{
	mc.DefaultShipmentLabelCreated: "label_created", mc.DefaultOrderShipped: "with_carrier", mc.DefaultShipmentOutForDelivery: "out_for_delivery",
	mc.DefaultShipmentPickupReady: "pickup_ready", mc.DefaultShipmentDelivered: "delivered", mc.DefaultShipmentProblem: "problem",
}

// #343: one parcel message per stage, by email or WhatsApp as the
// customer chose, carrier, barcode and link in each, never for an order
// whose sales channel tells the customer itself. "Label created" starts
// off.
func TestDefaultTemplates_parcelMessages(t *testing.T) {
	for _, lang := range allLocales {
		for key, stage := range parcelDefaults {
			d, ok := mc.DefaultTemplateFor(key, lang)
			require.True(t, ok, key)
			assert.Equal(t, mc.TriggerShipmentStage, d.TriggerSubject, key)
			assert.Nil(t, d.Rule.ChannelOverride, "%s goes the way the customer chose", key)
			assert.Equal(t, key != mc.DefaultShipmentLabelCreated, d.Rule.Enabled, key)
			assert.Contains(t, d.Template.Channels, messaging.ChannelWhatsApp, key)
			assert.Contains(t, d.Template.TextBody, "{{tracking_url}}", "%s %s", key, lang)
			if key != mc.DefaultOrderShipped {
				assert.Contains(t, d.Template.TextBody, "{{tracking_barcode}}", "%s %s", key, lang)
				assert.Contains(t, d.Template.TextBody, "{{carrier}}", "%s %s", key, lang)
			}
			assert.Contains(t, d.Template.Body, "{{tracking_url}}", key)
			for other, otherStage := range parcelDefaults {
				data := map[string]any{"stage": otherStage, "channel_tells_customer": false}
				assert.Equal(t, other == key, d.Rule.Matches(data), "%s on %s", key, other)
			}
			assert.True(t, d.Rule.Matches(map[string]any{"stage": stage, "channel_tells_customer": false}))
			assert.False(t, d.Rule.Matches(map[string]any{"stage": stage, "channel_tells_customer": true}), "the channel told them")
		}
	}
}

var packingChangeDefaults = map[string]string{
	mc.DefaultItemRefunded: mc.ChangeKindRefund, mc.DefaultItemReplaced: mc.ChangeKindReplacement, mc.DefaultItemsRefundedReplaced: mc.ChangeKindBoth,
}

// The channel does not know what packing changed: nobody else tells a
// WooCommerce customer, so these rules do not skip marketplace orders.
// Each fires on its own change_kind only.
func TestDefaultTemplates_packingChangesReachEveryChannel(t *testing.T) {
	for key, kind := range packingChangeDefaults {
		d, ok := mc.DefaultTemplateFor(key, locale.English)
		require.True(t, ok, key)
		assert.Equal(t, mc.TriggerItemsChanged, d.TriggerSubject)
		for _, source := range []string{"internal", "woocommerce", "bol"} {
			for _, k := range []string{mc.ChangeKindRefund, mc.ChangeKindReplacement, mc.ChangeKindBoth} {
				data := map[string]any{"order_source": source, "change_kind": k}
				assert.Equal(t, k == kind, d.Rule.Matches(data), "%s for %s from %s", key, k, source)
			}
		}
	}
}

// Packing finishes before any refund is paid: the built-in texts say it
// will be refunded, never that it was, and keep staff's reason internal.
func TestDefaultTemplates_packingChangesNeverSayRefundedNorTheReason(t *testing.T) {
	past := map[locale.Locale][]string{
		locale.English: {"we refunded", "have refunded", "was refunded"}, locale.Dutch: {"hebben terugbetaald", "is terugbetaald"}, locale.Portuguese: {"reembolsamos ", "foi reembolsado"},
	}
	for _, lang := range allLocales {
		for key := range packingChangeDefaults {
			d, _ := mc.DefaultTemplateFor(key, lang)
			all := strings.ToLower(d.Template.Subject + d.Template.Body + d.Template.TextBody)
			for _, p := range past[lang] {
				assert.NotContains(t, all, p, "%s %s", key, lang)
			}
			assert.NotContains(t, all, "{{reason}}", "%s %s", key, lang)
		}
	}
}

func TestDefaultTemplates_packingChangesListEveryChangeEscaped(t *testing.T) {
	d, _ := mc.DefaultTemplateFor(mc.DefaultItemsRefundedReplaced, locale.English)
	data := map[string]any{
		"customer_first_name": "Ana", "order_number": "1001", "store_name": "Shop", "refund_total": "€ 4,99", "staff_note": "<b>sorry</b>",
		"refunded_items": []any{map[string]any{"name": "Jam <script>", "quantity": 1, "amount": "€ 4,99", "reason": "no stock"}}, "refunded_item_count": 1,
		"replaced_items": []any{map[string]any{"original_name": "Tea", "original_quantity": 2, "new_name": "Green tea", "new_quantity": 2}}, "replaced_item_count": 1,
		"extra_items": []any{}, "extra_item_count": 0,
	}
	body := mc.Render(d.Template.Body, data, html.EscapeString)
	assert.Contains(t, body, "Jam &lt;script&gt;")
	assert.Contains(t, body, "&lt;b&gt;sorry&lt;/b&gt;")
	assert.Contains(t, body, "Green tea")
	assert.NotContains(t, body, "no stock")
	assert.Equal(t, 1, strings.Count(body, "Jam &lt;script&gt;"), "each change listed once")
}

// #335: items added with a price come off the refund; the messages never
// promise a refund of nothing and say what is still to pay.
func TestDefaultTemplates_packingChangesSettleTheAddedItems(t *testing.T) {
	base := func(refund, added, owed string) map[string]any {
		return map[string]any{"customer_first_name": "Ana", "order_number": "1001", "store_name": "Shop",
			"refunded_items": []any{map[string]any{"name": "Cheese bread", "quantity": 3, "amount": "€ 10,41"}}, "refunded_item_count": 1,
			"extra_items": []any{map[string]any{"name": "Guava jam", "quantity": 1, "price": "€ 7,99"}}, "extra_item_count": 1,
			"refund_total": refund, "refund_due": refund, "refunded_total": "€ 10,41", "added_total": added, "added_due": added, "still_to_pay": owed}
	}
	for _, lang := range allLocales {
		d, _ := mc.DefaultTemplateFor(mc.DefaultItemRefunded, lang)
		render := func(data map[string]any) string {
			return mc.Render(d.Template.Body, data, html.EscapeString) + mc.Render(d.Template.TextBody, data, func(s string) string { return s })
		}
		partly := render(base("€ 2,42", "€ 7,99", ""))
		assert.Contains(t, partly, "€ 2,42", lang)
		assert.Contains(t, partly, "-€ 7,99", lang)
		assert.NotContains(t, partly, "€ 10,41 ", lang)

		none := base("", "€ 10,41", "")
		none["refund_total"] = "€ 0,00"
		text := mc.Render(d.Template.TextBody, none, func(s string) string { return s })
		assert.NotContains(t, text, "€ 0,00", "%s: no refund of nothing promised", lang)

		owed := render(base("", "€ 12,41", "€ 2,00"))
		assert.Contains(t, owed, "€ 2,00", lang)
	}
}

var refundDefaults = map[string]bool{mc.DefaultRefundIssued: true, mc.DefaultRefundReview: true}

// #342: the refund messages leave out the orders whose channel tells the
// customer itself (channel_tells_refund: Bol, and WooCommerce until the
// shop switches it on), name the item and -- once paid back -- what is
// left or that the order is refunded in full, and the credit note when
// one goes with the email.
func TestDefaultTemplates_refundMessages(t *testing.T) {
	for _, lang := range allLocales {
		for _, d := range mc.DefaultTemplates(lang) {
			if !refundDefaults[d.Key] {
				continue
			}
			trigger, ok := mc.TriggerFor(d.TriggerSubject)
			require.True(t, ok, d.Key)
			assert.Equal(t, "refund_id", trigger.MessageKeyField, "%s: once per refund", d.Key)
			data := trigger.SampleData()
			data["channel_tells_refund"] = true
			assert.False(t, d.Rule.Matches(data), "%s %s: the channel tells it", d.Key, lang)
			data["channel_tells_refund"] = false
			assert.True(t, d.Rule.Matches(data), "%s %s", d.Key, lang)
			assert.True(t, d.Rule.Enabled, d.Key)
			require.NotNil(t, d.Rule.ChannelOverride)
			assert.Equal(t, messaging.ChannelEmail, *d.Rule.ChannelOverride, d.Key)

			body := mc.Render(d.Template.Body, data, html.EscapeString)
			text := mc.Render(d.Template.TextBody, data, func(s string) string { return s })
			for _, out := range []string{body, text} {
				assert.Contains(t, out, "Pão de queijo 400g", "%s %s: the item", d.Key, lang)
				assert.NotContains(t, out, "{{", "%s %s", d.Key, lang)
			}
			if d.Key == mc.DefaultRefundReview {
				assert.NotContains(t, body, "€ 27,71", "%s %s: nothing is paid back yet", d.Key, lang)
				continue
			}
			assert.Contains(t, body, "€ 27,71", "%s %s: what is left", lang, d.Key)
			assert.Contains(t, body, "CN-2026-0007", "%s %s: the credit note", lang, d.Key)
			data["refund_full"], data["remaining_total"], data["credit_note_number"] = true, "€ 0,00", ""
			full := mc.Render(d.Template.Body, data, html.EscapeString)
			assert.NotContains(t, full, "€ 0,00", "%s %s: nothing left is not shown", d.Key, lang)
			assert.NotContains(t, full, "CN-2026-0007", "%s %s: no credit note, no line", d.Key, lang)
			assert.NotEqual(t, body, full, "%s %s: a full refund reads differently", d.Key, lang)
		}
	}
}

// #341: the stock alerts go to the team by email, name the product, its
// SKU, picture, quantity and line, and link to it.
func TestDefaultTemplates_stockAlerts(t *testing.T) {
	for _, lang := range allLocales {
		for key, trigger := range map[string]string{mc.DefaultProductStockLow: mc.TriggerProductStockLow, mc.DefaultProductStockOut: mc.TriggerProductStockOut} {
			d, ok := mc.DefaultTemplateFor(key, lang)
			require.True(t, ok, key)
			assert.Equal(t, trigger, d.TriggerSubject)
			assert.Equal(t, mc.AudienceStaff, mc.AudienceFor(trigger).Kind)
			assert.True(t, d.Rule.Enabled, key)
			tr, _ := mc.TriggerFor(trigger)
			body := mc.Render(d.Template.Body, tr.SampleData(), html.EscapeString)
			for _, want := range []string{"Pão de queijo 400g", "PQ-400", "https://placehold.co/112x112/png", "https://admin.example.com/products/…"} {
				assert.Contains(t, body, want, "%s %s", key, lang)
			}
			assert.NotContains(t, body+mc.Render(d.Template.Subject, tr.SampleData(), html.EscapeString), "{{", "%s %s", key, lang)
		}
	}
}
