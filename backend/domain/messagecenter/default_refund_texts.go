package messagecenter

import "github.com/adirkuhn/commerceos/domain/locale"

// refundLabels are the refund messages' block labels: what is left of
// the order, and the line on the credit note that goes with the email.
type refundLabels struct {
	remaining, creditNote string
}

// refundTexts are the refund messages (#342), each sent once per refund.
// "Refund issued" goes only once the money is paid back, so it may say
// so; "Refund under review" never does. Both name the refunded item when
// it is known; the issued one says what is left of the order -- or that
// it is refunded in full -- and names the credit note when it is issued.
type refundTexts struct {
	labels         refundLabels
	issued, review messageTexts
}

var refundTextsByLocale = map[locale.Locale]refundTexts{
	locale.English: {
		labels: refundLabels{remaining: "Left of your order", creditNote: "Your credit note {{credit_note_number}} is attached."},
		issued: messageTexts{
			name: "Refund issued", description: "Sent to the customer once a refund is paid back, once per refund: the item, the amount, what is left of the order and the credit note when it is issued.",
			subject: "Refund for order #{{order_number}}",
			heading: "We refunded {{refund_amount}}",
			intro:   "We refunded {{refund_amount}} for your order #{{order_number}} using your original payment method ({{payment_method}}).{{#refund_full}} Your order is now refunded in full.{{/refund_full}} It can take a few days to show up on your account.",
			text:    "Hi {{customer_first_name}}, we refunded {{refund_amount}} for your order #{{order_number}} at {{store_name}}{{#item_name}} ({{quantity}} × {{item_name}}){{/item_name}}.{{#refund_full}} Your order is now refunded in full.{{/refund_full}}{{^refund_full}} Left of your order: {{remaining_total}}.{{/refund_full}} It can take a few days to show up.",
		},
		review: messageTexts{
			name: "Refund under review", description: "Sent to the customer when a refund needs a manual check before it is paid, once per refund.", subject: "We're reviewing the refund for order #{{order_number}}",
			heading: "Your refund is being reviewed",
			intro:   "We're checking the refund of {{refund_amount}}{{#item_name}} for {{quantity}} × {{item_name}}{{/item_name}} of your order #{{order_number}} and will get back to you soon.",
			text:    "Hi {{customer_first_name}}, we're checking the refund of {{refund_amount}}{{#item_name}} for {{quantity}} × {{item_name}}{{/item_name}} of your order #{{order_number}} at {{store_name}} and will get back to you soon.",
		},
	},
	locale.Portuguese: {
		labels: refundLabels{remaining: "Restante do pedido", creditNote: "Sua nota de crédito {{credit_note_number}} está em anexo."},
		issued: messageTexts{
			name: "Reembolso efetuado", description: "Enviado ao cliente quando um reembolso é pago, uma vez por reembolso: o item, o valor, o restante do pedido e a nota de crédito quando emitida.",
			subject: "Reembolso do pedido #{{order_number}}",
			heading: "Reembolsamos {{refund_amount}}",
			intro:   "Reembolsamos {{refund_amount}} do seu pedido #{{order_number}} no meio de pagamento original ({{payment_method}}).{{#refund_full}} Seu pedido agora está reembolsado por completo.{{/refund_full}} Pode levar alguns dias para aparecer na sua conta.",
			text:    "Olá {{customer_first_name}}, reembolsamos {{refund_amount}} do seu pedido #{{order_number}} na {{store_name}}{{#item_name}} ({{quantity}} × {{item_name}}){{/item_name}}.{{#refund_full}} Seu pedido agora está reembolsado por completo.{{/refund_full}}{{^refund_full}} Restante do pedido: {{remaining_total}}.{{/refund_full}} Pode levar alguns dias para aparecer.",
		},
		review: messageTexts{
			name: "Reembolso em análise", description: "Enviado ao cliente quando um reembolso precisa de verificação manual antes de ser pago, uma vez por reembolso.", subject: "Estamos analisando o reembolso do pedido #{{order_number}}",
			heading: "Seu reembolso está em análise",
			intro:   "Estamos verificando o reembolso de {{refund_amount}}{{#item_name}} por {{quantity}} × {{item_name}}{{/item_name}} do seu pedido #{{order_number}} e retornaremos em breve.",
			text:    "Olá {{customer_first_name}}, estamos verificando o reembolso de {{refund_amount}}{{#item_name}} por {{quantity}} × {{item_name}}{{/item_name}} do seu pedido #{{order_number}} na {{store_name}} e retornaremos em breve.",
		},
	},
	locale.Dutch: {
		labels: refundLabels{remaining: "Rest van je bestelling", creditNote: "Je creditnota {{credit_note_number}} zit in de bijlage."},
		issued: messageTexts{
			name: "Terugbetaling uitgevoerd", description: "Naar de klant zodra een terugbetaling is uitgevoerd, één keer per terugbetaling: het artikel, het bedrag, wat er van de bestelling over is en de creditnota als die is uitgegeven.",
			subject: "Terugbetaling voor bestelling #{{order_number}}",
			heading: "We hebben {{refund_amount}} terugbetaald",
			intro:   "We hebben {{refund_amount}} voor je bestelling #{{order_number}} terugbetaald via je oorspronkelijke betaalmethode ({{payment_method}}).{{#refund_full}} Je bestelling is nu helemaal terugbetaald.{{/refund_full}} Het kan een paar dagen duren voordat je het op je rekening ziet.",
			text:    "Hoi {{customer_first_name}}, we hebben {{refund_amount}} voor je bestelling #{{order_number}} bij {{store_name}} terugbetaald{{#item_name}} ({{quantity}} × {{item_name}}){{/item_name}}.{{#refund_full}} Je bestelling is nu helemaal terugbetaald.{{/refund_full}}{{^refund_full}} Rest van je bestelling: {{remaining_total}}.{{/refund_full}} Het kan een paar dagen duren voordat je het ziet.",
		},
		review: messageTexts{
			name: "Terugbetaling in behandeling", description: "Naar de klant wanneer een terugbetaling eerst handmatig gecontroleerd moet worden, één keer per terugbetaling.", subject: "We bekijken de terugbetaling voor bestelling #{{order_number}}",
			heading: "Je terugbetaling wordt bekeken",
			intro:   "We controleren de terugbetaling van {{refund_amount}}{{#item_name}} voor {{quantity}} × {{item_name}}{{/item_name}} van je bestelling #{{order_number}} en laten snel van ons horen.",
			text:    "Hoi {{customer_first_name}}, we controleren de terugbetaling van {{refund_amount}}{{#item_name}} voor {{quantity}} × {{item_name}}{{/item_name}} van je bestelling #{{order_number}} bij {{store_name}} en laten snel van ons horen.",
		},
	},
}
