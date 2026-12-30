package messagecenter

import (
	"context"

	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
)

// MessageLanguageField is the event data field with the language staff
// chose for one message (the packing review screen, #297 part 4).
const MessageLanguageField = "message_language"

// productNameTranslator names SKUs' products in another language -- only
// the SKUs whose product the shop translated.
type productNameTranslator interface {
	NamesIn(ctx context.Context, skuIDs []string, l locale.Locale) (map[string]string, error)
}

// loadedMessage is everything an event's message is made of, before it
// is written in a language.
type loadedMessage struct {
	trigger  mcDomain.Trigger
	payload  map[string]any
	profile  *settingsDomain.CompanyProfile
	settings *settingsDomain.TenantSettings
	order    *loadedOrder
	tracking mcDomain.TrackingSettings
	look     mcDomain.EmailLook
}

// shop is the shop's language, as the tenant saved it ("" never saved).
func (m *loadedMessage) shop() locale.Locale { return m.settings.Language }

// language is the language the message goes in for its audience: the
// shop's for staff; for the customer, staff's choice for this message,
// the order's, the customer's own, the shop's (mcDomain.LanguageChoice).
func (m *loadedMessage) language() locale.Locale {
	if m.trigger.Audience.Kind != mcDomain.AudienceCustomer {
		return m.shop().OrDefault()
	}
	c := mcDomain.LanguageChoice{Shop: m.shop()}
	data := templateData(m.payload)
	if chosen, _ := data[MessageLanguageField].(string); chosen != "" {
		c.Chosen = locale.Locale(chosen)
	}
	if m.order != nil {
		c.Order = m.order.order.Language
		if m.order.customer != nil {
			c.Customer = locale.Locale(m.order.customer.Invoicing.Language)
		}
	}
	return c.Resolve()
}

// dataIn is everything a template sees, written in lang: amounts, status
// names and -- when the shop translated them -- product names. In the
// shop's own language it is exactly what it always was.
func (uc *EvaluateAutomationRulesUseCase) dataIn(ctx context.Context, m *loadedMessage, lang locale.Locale) (map[string]any, error) {
	if lang == m.shop().OrDefault() {
		lang = m.shop()
	}
	data := templateData(m.payload)
	merge(data, storeVars(m.profile))
	merge(data, m.look.Variables())
	if m.order != nil {
		merge(data, orderVars(m.order, lang, m.settings.DateFormat))
		data["channel_tells_customer"] = m.tracking.ChannelTellsCustomer(m.order.source)
		data["channel_tells_refund"] = m.tracking.ChannelTellsRefund(m.order.source)
	}
	merge(data, eventVars(m.payload, m.order, lang))
	if m.order != nil && m.order.shipment != nil {
		stage, _ := data["stage"].(string)
		merge(data, mcDomain.DeliveryVariables(m.order.shipment.DeliveryWindow, stage, uc.now(), lang))
		merge(data, mcDomain.PickupVariables(m.order.shipment.PickupPoint, stage))
	}
	merge(data, changeVars(data, m.order, lang))
	if lang == m.shop() || m.order == nil || uc.orders.ProductNames == nil {
		return data, nil
	}
	return data, uc.translateNames(ctx, data, m.order, lang)
}

// translateNames names the order's products in lang where the shop
// translated them: its items and the packing changes' items.
func (uc *EvaluateAutomationRulesUseCase) translateNames(ctx context.Context, data map[string]any, lo *loadedOrder, lang locale.Locale) error {
	lineSKU := map[string]string{}
	var skus []string
	for _, l := range lo.lines {
		if l.SKUID != nil && *l.SKUID != "" {
			lineSKU[l.ID] = *l.SKUID
			skus = append(skus, *l.SKUID)
		}
	}
	for _, r := range listOf(data["replaced_items"]) {
		if id, _ := copyRow(r)["new_sku_id"].(string); id != "" {
			skus = append(skus, id)
		}
	}
	names, err := uc.orders.ProductNames.NamesIn(ctx, skus, lang)
	if err != nil || len(names) == 0 {
		return err
	}
	rename := func(key string, row map[string]any, sku string) {
		if n, ok := names[sku]; ok {
			row[key] = n
		}
	}
	items := listOf(data["items"])
	for i, l := range lo.lines {
		if i < len(items) && l.SKUID != nil {
			row := copyRow(items[i])
			rename("name", row, *l.SKUID)
			items[i] = row
		}
	}
	data["items"] = items
	refunded := listOf(data["refunded_items"])
	for i, r := range refunded {
		row := copyRow(r)
		id, _ := row["line_item_id"].(string)
		rename("name", row, lineSKU[id])
		refunded[i] = row
	}
	data["refunded_items"] = refunded
	// A refund's own item (#342).
	if _, ok := data["item_name"].(string); ok {
		id, _ := data["line_item_id"].(string)
		rename("item_name", data, lineSKU[id])
	}
	replaced := listOf(data["replaced_items"])
	for i, r := range replaced {
		row := copyRow(r)
		id, _ := row["line_item_id"].(string)
		rename("original_name", row, lineSKU[id])
		newSKU, _ := row["new_sku_id"].(string)
		rename("new_name", row, newSKU)
		replaced[i] = row
	}
	data["replaced_items"] = replaced
	return nil
}

// languageTexts writes one message in up to a few languages, each once.
type languageTexts struct {
	uc     *EvaluateAutomationRulesUseCase
	m      *loadedMessage
	byLang map[locale.Locale]map[string]any
}

func (t *languageTexts) data(ctx context.Context, lang locale.Locale) (map[string]any, error) {
	if d, ok := t.byLang[lang]; ok {
		return d, nil
	}
	d, err := t.uc.dataIn(ctx, t.m, lang)
	if err != nil {
		return nil, err
	}
	t.byLang[lang] = d
	return d, nil
}
