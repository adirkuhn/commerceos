package messagecenter

import "github.com/adirkuhn/commerceos/domain/locale"

// expectedDeliveryByLocale is the sentence that says when a parcel is
// expected (#387), with the date only when it is not today (see
// DeliveryVariables). Expected, never promised.
var expectedDeliveryByLocale = map[locale.Locale]string{
	locale.English:    "Expected {{#delivery_date}}on {{delivery_date}} {{/delivery_date}}between {{delivery_from}} and {{delivery_until}}.",
	locale.Portuguese: "Previsão: {{#delivery_date}}{{delivery_date}}, {{/delivery_date}}entre {{delivery_from}} e {{delivery_until}}.",
	locale.Dutch:      "Verwacht {{#delivery_date}}op {{delivery_date}} {{/delivery_date}}tussen {{delivery_from}} en {{delivery_until}}.",
}

// expectedLine is the WhatsApp line with the expected delivery time, only
// when it is known: no empty line when not.
func expectedLine(l locale.Locale) string {
	return "{{#delivery_from}}" + expectedDeliveryByLocale[l] + "\n{{/delivery_from}}"
}

// deliveryBlock is the email's expected delivery time, only when known:
// without it the email is exactly as before.
func deliveryBlock(l layoutTexts) string {
	return `{{#delivery_from}}<p style="margin:0 0 16px"><strong>` + l.expected + `</strong></p>
{{/delivery_from}}`
}
