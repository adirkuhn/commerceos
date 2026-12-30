package messagecenter_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
)

// A shop in Portuguese with the built-in order status message, as a shop
// gets it: its words in Portuguese, English and Dutch.
func portugueseShop(t *testing.T, key string) (*stubAutomationRuleRepo, *stubMessageTemplateRepo) {
	t.Helper()
	d, ok := mcDomain.DefaultTemplateFor(key, locale.Portuguese)
	require.True(t, ok)
	tmpl, rule := d.Template, d.Rule
	tmpl.ID, rule.ID, rule.TemplateID = "tmpl-1", "rule-1", "tmpl-1"
	return &stubAutomationRuleRepo{bySubject: []mcDomain.AutomationRule{rule}},
		&stubMessageTemplateRepo{byID: map[string]mcDomain.MessageTemplate{tmpl.ID: tmpl}}
}

func customerIn(lang string) customersDomain.Customer {
	return customersDomain.Customer{ID: "cust-1", FirstName: "Ana", Email: "ana@example.com", PhoneE164: "+31600000001", PhoneConfirmedAt: &confirmedPhone,
		Invoicing: customersDomain.Invoicing{Language: lang}}
}

type languageCase struct {
	customer     *customersDomain.Customer
	order        omsDomain.SalesOrder
	payload      map[string]any
	extra        []string
	whatsapp     bool
	productNames *fakeProductNames
	lines        []omsDomain.SalesOrderLineItem
}

func sendStatusChanged(t *testing.T, key string, c languageCase) (*fakeEmailClient, *fakeEvolutionAPIClient, *recordedEmails) {
	t.Helper()
	rules, templates := portugueseShop(t, key)
	if len(c.extra) > 0 {
		rules.bySubject[0].ExtraRecipients = c.extra
	}
	if c.whatsapp {
		rules.bySubject[0].ChannelOverride = nil
	}
	customers := map[string]customersDomain.Customer{}
	if c.customer != nil {
		customers[c.customer.ID] = *c.customer
	}
	conns := &fakeConnectionRepo{}
	if c.whatsapp {
		conns.conns = []integrationsDomain.Connection{whatsappConnection(t)}
	}
	email, wa, history := &fakeEmailClient{}, &fakeEvolutionAPIClient{}, &recordedEmails{}
	uc := newEvalUseCase(t, evalDeps{
		ruleRepo: rules, templateRepo: templates, conns: conns, emailClient: email, evoClient: wa, history: history,
		salesOrders:  &fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{"order-1": c.order}},
		customers:    &fakeCustomerRepo{byID: customers},
		lines:        map[string][]omsDomain.SalesOrderLineItem{"order-1": c.lines},
		settings:     &settingsDomain.TenantSettings{Language: locale.Portuguese},
		productNames: c.productNames,
		txs:          3,
	})
	payload := c.payload
	if payload == nil {
		payload = map[string]any{"sales_order_id": "order-1"}
	}
	subject := "oms.sales_order.status_changed"
	if key != mcDomain.DefaultOrderStatus {
		d, _ := mcDomain.DefaultTemplateFor(key, locale.Portuguese)
		subject = d.TriggerSubject
	}
	require.NoError(t, uc.Execute(tenantCtx(), subject, "evt-1", payload))
	return email, wa, history
}

// The Portuguese shop's English, Dutch and Portuguese customers each get
// the subject, words, amounts and status name in their own language.
func TestEvaluateAutomationRules_eachCustomerInTheirOwnLanguage(t *testing.T) {
	status := string(omsDomain.SalesOrderStatusShipped)
	for _, tc := range []struct {
		lang    locale.Locale
		subject string
	}{
		{locale.English, "Order #1001: " + mcDomain.OrderStatusLabel(status, locale.English)},
		{locale.Dutch, "Bestelling #1001: " + mcDomain.OrderStatusLabel(status, locale.Dutch)},
		{locale.Portuguese, "Pedido #1001: " + mcDomain.OrderStatusLabel(status, locale.Portuguese)},
	} {
		t.Run(string(tc.lang), func(t *testing.T) {
			c := customerIn(string(tc.lang))
			lines := []omsDomain.SalesOrderLineItem{{ID: "li-1", Name: "Guaraná", Quantity: 1, PriceMinorUnits: 123456, TotalMinorUnits: 123456}}
			email, _, history := sendStatusChanged(t, mcDomain.DefaultOrderStatus, languageCase{customer: &c, order: orderFixture(), lines: lines})

			require.Len(t, email.sent, 1)
			assert.Equal(t, tc.subject, email.sent[0].Subject)
			assert.Contains(t, email.sent[0].HTMLBody, tc.lang.FormatMoney(123456, "EUR"))
			require.Len(t, history.got, 1)
			assert.Equal(t, tc.lang, history.got[0].Language, "the Sent list shows the language")
		})
	}
	assert.NotEqual(t, locale.English.FormatMoney(123456, "EUR"), locale.Dutch.FormatMoney(123456, "EUR"), "the amounts really differ")
}

// The language is staff's choice for this message, the order's (#386), the
// customer's, then the shop's -- never guessed from the country.
func TestEvaluateAutomationRules_theLanguageOrder(t *testing.T) {
	inDutch := orderFixture()
	inDutch.Language = locale.Dutch
	inDutch.Shipping.Country = "BR"
	noCustomer := inDutch
	noCustomer.CustomerID = nil
	noCustomer.Billing.Email = "guest@example.com"
	unknown := orderFixture()
	unknown.Shipping.Country = "GB"
	english, without := customerIn("en"), customerIn("")

	for _, tc := range []struct {
		name string
		c    languageCase
		want string
	}{
		{"staff chose Dutch", languageCase{customer: &english, order: inDutch, payload: map[string]any{"sales_order_id": "order-1", appmc.MessageLanguageField: "nl"}}, "Bestelling"},
		{"the order's Dutch over the customer's English", languageCase{customer: &english, order: inDutch}, "Bestelling"},
		{"an order without a language: the customer's", languageCase{customer: &english, order: unknown}, "Order"},
		{"a customer without a language: the order's", languageCase{customer: &without, order: inDutch}, "Bestelling"},
		{"an order without a customer: the order's", languageCase{order: noCustomer}, "Bestelling"},
		{"nothing known: the shop's, not the country's", languageCase{customer: &without, order: unknown}, "Pedido"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			email, _, _ := sendStatusChanged(t, mcDomain.DefaultOrderStatus, tc.c)
			require.Len(t, email.sent, 1)
			assert.Contains(t, email.sent[0].Subject, tc.want+" #1001")
		})
	}
}

// A template without the customer's language sends the whole message in
// the shop's: subject, words, amounts and status name -- never mixed.
func TestEvaluateAutomationRules_aMissingTranslationIsTheWholeMessageInTheShopsLanguage(t *testing.T) {
	rules, templates := portugueseShop(t, mcDomain.DefaultOrderStatus)
	tmpl := templates.byID["tmpl-1"]
	tmpl.Translations = map[locale.Locale]mcDomain.TemplateText{} // edited: the other languages missing
	templates.byID["tmpl-1"] = tmpl
	c := customerIn("en")
	email, history := &fakeEmailClient{}, &recordedEmails{}
	uc := newEvalUseCase(t, evalDeps{
		ruleRepo: rules, templateRepo: templates, conns: &fakeConnectionRepo{}, emailClient: email, history: history,
		salesOrders: &fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{"order-1": orderFixture()}},
		customers:   &fakeCustomerRepo{byID: map[string]customersDomain.Customer{"cust-1": c}},
		settings:    &settingsDomain.TenantSettings{Language: locale.Portuguese},
	})

	require.NoError(t, uc.Execute(tenantCtx(), "oms.sales_order.status_changed", "evt-1", map[string]any{"sales_order_id": "order-1"}))

	require.Len(t, email.sent, 1)
	label := mcDomain.OrderStatusLabel(string(omsDomain.SalesOrderStatusShipped), locale.Portuguese)
	assert.Equal(t, "Pedido #1001: "+label, email.sent[0].Subject)
	assert.Contains(t, email.sent[0].HTMLBody, label)
	assert.NotContains(t, email.sent[0].HTMLBody, mcDomain.OrderStatusLabel(string(omsDomain.SalesOrderStatusShipped), locale.English))
	assert.Equal(t, locale.Portuguese, history.got[0].Language)
}

// A shop that changes nothing sends exactly the words it sent before
// languages: a template saved by the previous release (no language, no
// translations) and the same template with all three languages give the
// shop's customers the same message.
func TestEvaluateAutomationRules_anUnchangedShopSendsTheSameWords(t *testing.T) {
	send := func(tmpl mcDomain.MessageTemplate, customer customersDomain.Customer, shop locale.Locale) messaging.Message {
		d, _ := mcDomain.DefaultTemplateFor(mcDomain.DefaultOrderStatus, shop)
		rule := d.Rule
		tmpl.ID, rule.ID, rule.TemplateID = "tmpl-1", "rule-1", "tmpl-1"
		email := &fakeEmailClient{}
		uc := newEvalUseCase(t, evalDeps{
			ruleRepo: &stubAutomationRuleRepo{bySubject: []mcDomain.AutomationRule{rule}}, templateRepo: &stubMessageTemplateRepo{byID: map[string]mcDomain.MessageTemplate{"tmpl-1": tmpl}},
			conns: &fakeConnectionRepo{}, emailClient: email,
			salesOrders: &fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{"order-1": orderFixture()}},
			customers:   &fakeCustomerRepo{byID: map[string]customersDomain.Customer{"cust-1": customer}},
			lines:       map[string][]omsDomain.SalesOrderLineItem{"order-1": {{ID: "li-1", SKUID: strPtr("sku-1"), Name: "Guaraná", Quantity: 2, PriceMinorUnits: 150, TotalMinorUnits: 300}}},
			settings:    &settingsDomain.TenantSettings{Language: shop},
		})
		require.NoError(t, uc.Execute(tenantCtx(), "oms.sales_order.status_changed", "evt-1", map[string]any{"sales_order_id": "order-1"}))
		require.Len(t, email.sent, 1)
		msg := email.sent[0]
		msg.MessageID = "" // new for every message
		return msg
	}
	for _, shop := range []locale.Locale{"", locale.English, locale.Dutch, locale.Portuguese} {
		d, _ := mcDomain.DefaultTemplateFor(mcDomain.DefaultOrderStatus, shop)
		previousRelease := d.Template
		previousRelease.TextLanguage, previousRelease.Translations = "", nil
		for _, customer := range []customersDomain.Customer{customerIn(""), customerIn("en"), customerIn("nl")} {
			before := send(previousRelease, customer, shop)
			assert.Equal(t, before, send(d.Template, customerIn(string(shop.OrDefault())), shop), "shop %q", shop)
			if customer.Invoicing.Language == "" {
				assert.Equal(t, before, send(d.Template, customer, shop), "shop %q, a customer without a language", shop)
			}
		}
	}
}

// Extra recipients get the customer's words; staff messages stay in the
// shop's language.
func TestEvaluateAutomationRules_extraRecipientsGetTheCustomersText(t *testing.T) {
	c := customerIn("nl")
	email, _, _ := sendStatusChanged(t, mcDomain.DefaultOrderStatus, languageCase{customer: &c, order: orderFixture(), extra: []string{"boss@example.com"}})

	require.Len(t, email.sent, 2)
	assert.Equal(t, email.sent[0].Subject, email.sent[1].Subject)
	assert.Contains(t, email.sent[1].Subject, "Bestelling")
}

func TestEvaluateAutomationRules_staffMessagesStayInTheShopsLanguage(t *testing.T) {
	d, _ := mcDomain.DefaultTemplateFor(mcDomain.DefaultStockCloseToExpiry, locale.Portuguese)
	tmpl, rule := d.Template, d.Rule
	tmpl.ID, rule.ID, rule.TemplateID = "tmpl-1", "rule-1", "tmpl-1"
	email := &fakeEmailClient{}
	uc := newEvalUseCase(t, evalDeps{
		ruleRepo: &stubAutomationRuleRepo{bySubject: []mcDomain.AutomationRule{rule}}, templateRepo: &stubMessageTemplateRepo{byID: map[string]mcDomain.MessageTemplate{"tmpl-1": tmpl}},
		conns: &fakeConnectionRepo{}, emailClient: email, staff: &stubCategoryRecipients{recipients: []string{"staff@example.com"}},
		settings: &settingsDomain.TenantSettings{Language: locale.Portuguese},
	})

	require.NoError(t, uc.Execute(tenantCtx(), mcDomain.TriggerStockCloseToExpiry, "evt-1",
		map[string]any{"window_days": float64(7), appmc.MessageLanguageField: "en", "items": []any{}}))

	require.Len(t, email.sent, 1)
	assert.Equal(t, mcDomain.DefaultTexts(mcDomain.DefaultStockCloseToExpiry)[locale.Portuguese].Subject[:2], email.sent[0].Subject[:2])
	assert.NotContains(t, email.sent[0].Subject, "products expire")
}

// Products are named in the customer's language where the shop
// translated them; the others keep the name on the order.
func TestEvaluateAutomationRules_productNamesInTheCustomersLanguage(t *testing.T) {
	c := customerIn("en")
	lines := []omsDomain.SalesOrderLineItem{
		{ID: "li-1", SKUID: strPtr("sku-1"), Name: "Pão de queijo", Quantity: 1, PriceMinorUnits: 500, TotalMinorUnits: 500},
		{ID: "li-2", SKUID: strPtr("sku-2"), Name: "Guaraná", Quantity: 1, PriceMinorUnits: 150, TotalMinorUnits: 150},
	}
	names := &fakeProductNames{names: map[string]map[locale.Locale]string{"sku-1": {locale.English: "Cheese bread"}}}
	email, _, _ := sendStatusChanged(t, mcDomain.DefaultOrderStatus, languageCase{customer: &c, order: orderFixture(), lines: lines, productNames: names})

	require.Len(t, email.sent, 1)
	assert.Contains(t, email.sent[0].HTMLBody, "Cheese bread")
	assert.NotContains(t, email.sent[0].HTMLBody, "Pão de queijo")
	assert.Contains(t, email.sent[0].HTMLBody, "Guaraná")
}

// The packing changes messages (#297 part 2) go in all three languages,
// by email and WhatsApp, each with its own amounts and product names.
func TestEvaluateAutomationRules_packingChangesInEveryLanguageByEmailAndWhatsApp(t *testing.T) {
	names := &fakeProductNames{names: map[string]map[locale.Locale]string{
		"sku-tea":   {locale.English: "Black tea", locale.Dutch: "Zwarte thee"},
		"sku-green": {locale.English: "Green tea", locale.Dutch: "Groene thee"},
	}}
	lines := []omsDomain.SalesOrderLineItem{{ID: "li-1", SKUID: strPtr("sku-tea"), Name: "Chá preto", Quantity: 2, PriceMinorUnits: 250, TotalMinorUnits: 500}}
	for _, lang := range []locale.Locale{locale.English, locale.Dutch, locale.Portuguese} {
		for _, key := range []string{mcDomain.DefaultItemRefunded, mcDomain.DefaultItemReplaced} {
			t.Run(string(lang)+" "+key, func(t *testing.T) {
				kind := map[string]string{mcDomain.DefaultItemRefunded: mcDomain.ChangeKindRefund, mcDomain.DefaultItemReplaced: mcDomain.ChangeKindReplacement}[key]
				payload := itemsChangedPayload(t, kind, "session-1")
				data := payload["data"].(map[string]any)
				data["refunded_items"] = []any{map[string]any{"line_item_id": "li-1", "name": "Chá preto", "quantity": float64(1), "amount_minor_units": float64(123456)}}
				data["replaced_items"] = []any{map[string]any{"line_item_id": "li-1", "original_name": "Chá preto", "original_quantity": float64(2),
					"new_sku_id": "sku-green", "new_name": "Chá verde", "new_quantity": float64(2)}}
				data["refund_total_minor_units"] = float64(123456)
				c := customerIn(string(lang))
				email, wa, history := sendStatusChanged(t, key, languageCase{customer: &c, order: orderFixture(), payload: payload,
					whatsapp: true, productNames: names, lines: lines})

				builtIn := mcDomain.DefaultTexts(key)[lang]
				require.Len(t, email.sent, 1)
				assert.Equal(t, strings.ReplaceAll(builtIn.Subject, "{{order_number}}", "1001"), email.sent[0].Subject)
				require.NotEmpty(t, wa.sentBody, "the WhatsApp message went")
				tea := map[locale.Locale]string{locale.English: "Black tea", locale.Dutch: "Zwarte thee", locale.Portuguese: "Chá preto"}[lang]
				assert.Contains(t, email.sent[0].HTMLBody, tea)
				if key == mcDomain.DefaultItemRefunded {
					assert.Contains(t, email.sent[0].HTMLBody, lang.FormatMoney(123456, "EUR"))
				} else {
					green := map[locale.Locale]string{locale.English: "Green tea", locale.Dutch: "Groene thee", locale.Portuguese: "Chá verde"}[lang]
					assert.Contains(t, email.sent[0].HTMLBody, green)
				}
				for _, e := range history.got {
					assert.Equal(t, lang, e.Language, e.Channel)
				}
			})
		}
	}
}
