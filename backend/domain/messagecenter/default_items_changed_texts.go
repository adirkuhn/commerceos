package messagecenter

import "github.com/adirkuhn/commerceos/domain/locale"

// changesLabels are the packing changes messages' block labels.
type changesLabels struct {
	refunded, refundTotal, replaced, extras string
}

// itemsChangedTexts are the three packing changes messages (#297), one
// per change_kind. They say a refund "will" be paid -- it is not paid yet
// when packing finishes ("Refund issued" is the message for money paid
// back) -- and never show staff's internal reason.
type itemsChangedTexts struct {
	labels                   changesLabels
	refunded, replaced, both messageTexts
}

var itemsChangedTextsByLocale = map[locale.Locale]itemsChangedTexts{
	locale.English: {
		labels: changesLabels{refunded: "To be refunded", refundTotal: "Refund", replaced: "Replaced", extras: "Also in your box"},
		refunded: messageTexts{
			name: "Item refunded", description: "Sent to the customer when packing refunds items of their order: which ones and how much will be refunded.",
			subject: "Order #{{order_number}}: an item is not available",
			heading: "Some items are not available",
			intro:   "We're sorry: we could not send everything you ordered in order #{{order_number}}. We will refund {{refund_total}} for the items below to your original payment method.",
			text: joinLines("Hi {{customer_first_name}}, we're sorry: some items of your order #{{order_number}} at {{store_name}} are not available.",
				"{{#refunded_items}}- {{quantity}} × {{name}}: {{amount}}", "{{/refunded_items}}We will refund {{refund_total}}.{{#staff_note}}", "{{staff_note}}{{/staff_note}}"),
		},
		replaced: messageTexts{
			name: "Item replaced", description: "Sent to the customer when packing replaces items of their order with other products.",
			subject: "Order #{{order_number}}: an item was replaced",
			heading: "We replaced an item",
			intro:   "One or more items of your order #{{order_number}} were not available, so we sent a replacement instead.",
			text: joinLines("Hi {{customer_first_name}}, some items of your order #{{order_number}} at {{store_name}} were not available, so we sent a replacement:",
				"{{#replaced_items}}- {{new_quantity}} × {{new_name}} instead of {{original_quantity}} × {{original_name}}", "{{/replaced_items}}{{#staff_note}}{{staff_note}}{{/staff_note}}"),
		},
		both: messageTexts{
			name: "Items refunded and replaced", description: "Sent to the customer when packing both replaces and refunds items of their order.",
			subject: "Order #{{order_number}}: changes to your order",
			heading: "Changes to your order",
			intro:   "Not everything in your order #{{order_number}} was available. We replaced some items and will refund {{refund_total}} for the others to your original payment method.",
			text: joinLines("Hi {{customer_first_name}}, not everything in your order #{{order_number}} at {{store_name}} was available.",
				"Replaced:", "{{#replaced_items}}- {{new_quantity}} × {{new_name}} instead of {{original_quantity}} × {{original_name}}", "{{/replaced_items}}Not available:",
				"{{#refunded_items}}- {{quantity}} × {{name}}: {{amount}}", "{{/refunded_items}}We will refund {{refund_total}}.{{#staff_note}}", "{{staff_note}}{{/staff_note}}"),
		},
	},
	locale.Portuguese: {
		labels: changesLabels{refunded: "A reembolsar", refundTotal: "Reembolso", replaced: "Substituído", extras: "Também na sua caixa"},
		refunded: messageTexts{
			name: "Item reembolsado", description: "Enviado ao cliente quando, na embalagem, itens do pedido são reembolsados: quais e quanto será reembolsado.",
			subject: "Pedido #{{order_number}}: um item não está disponível",
			heading: "Alguns itens não estão disponíveis",
			intro:   "Sentimos muito: não conseguimos enviar tudo o que você pediu no pedido #{{order_number}}. Vamos reembolsar {{refund_total}} pelos itens abaixo no meio de pagamento original.",
			text: joinLines("Olá {{customer_first_name}}, sentimos muito: alguns itens do seu pedido #{{order_number}} na {{store_name}} não estão disponíveis.",
				"{{#refunded_items}}- {{quantity}} × {{name}}: {{amount}}", "{{/refunded_items}}Vamos reembolsar {{refund_total}}.{{#staff_note}}", "{{staff_note}}{{/staff_note}}"),
		},
		replaced: messageTexts{
			name: "Item substituído", description: "Enviado ao cliente quando, na embalagem, itens do pedido são substituídos por outros produtos.",
			subject: "Pedido #{{order_number}}: um item foi substituído",
			heading: "Substituímos um item",
			intro:   "Um ou mais itens do seu pedido #{{order_number}} não estavam disponíveis, então enviamos um substituto.",
			text: joinLines("Olá {{customer_first_name}}, alguns itens do seu pedido #{{order_number}} na {{store_name}} não estavam disponíveis, então enviamos um substituto:",
				"{{#replaced_items}}- {{new_quantity}} × {{new_name}} no lugar de {{original_quantity}} × {{original_name}}", "{{/replaced_items}}{{#staff_note}}{{staff_note}}{{/staff_note}}"),
		},
		both: messageTexts{
			name: "Itens reembolsados e substituídos", description: "Enviado ao cliente quando, na embalagem, itens do pedido são substituídos e reembolsados.",
			subject: "Pedido #{{order_number}}: alterações no seu pedido",
			heading: "Alterações no seu pedido",
			intro:   "Nem tudo do seu pedido #{{order_number}} estava disponível. Substituímos alguns itens e vamos reembolsar {{refund_total}} pelos outros no meio de pagamento original.",
			text: joinLines("Olá {{customer_first_name}}, nem tudo do seu pedido #{{order_number}} na {{store_name}} estava disponível.",
				"Substituídos:", "{{#replaced_items}}- {{new_quantity}} × {{new_name}} no lugar de {{original_quantity}} × {{original_name}}", "{{/replaced_items}}Não disponíveis:",
				"{{#refunded_items}}- {{quantity}} × {{name}}: {{amount}}", "{{/refunded_items}}Vamos reembolsar {{refund_total}}.{{#staff_note}}", "{{staff_note}}{{/staff_note}}"),
		},
	},
	locale.Dutch: {
		labels: changesLabels{refunded: "Wordt terugbetaald", refundTotal: "Terugbetaling", replaced: "Vervangen", extras: "Ook in je pakket"},
		refunded: messageTexts{
			name: "Artikel terugbetaald", description: "Naar de klant wanneer bij het inpakken artikelen van de bestelling worden terugbetaald: welke en hoeveel er wordt terugbetaald.",
			subject: "Bestelling #{{order_number}}: een artikel is niet beschikbaar",
			heading: "Sommige artikelen zijn niet beschikbaar",
			intro:   "Het spijt ons: we konden niet alles uit je bestelling #{{order_number}} versturen. We betalen {{refund_total}} voor de artikelen hieronder terug via je oorspronkelijke betaalmethode.",
			text: joinLines("Hoi {{customer_first_name}}, het spijt ons: sommige artikelen uit je bestelling #{{order_number}} bij {{store_name}} zijn niet beschikbaar.",
				"{{#refunded_items}}- {{quantity}} × {{name}}: {{amount}}", "{{/refunded_items}}We betalen {{refund_total}} terug.{{#staff_note}}", "{{staff_note}}{{/staff_note}}"),
		},
		replaced: messageTexts{
			name: "Artikel vervangen", description: "Naar de klant wanneer bij het inpakken artikelen van de bestelling door andere producten worden vervangen.",
			subject: "Bestelling #{{order_number}}: een artikel is vervangen",
			heading: "We hebben een artikel vervangen",
			intro:   "Een of meer artikelen uit je bestelling #{{order_number}} waren niet beschikbaar, daarom hebben we een vervanger gestuurd.",
			text: joinLines("Hoi {{customer_first_name}}, sommige artikelen uit je bestelling #{{order_number}} bij {{store_name}} waren niet beschikbaar, daarom hebben we een vervanger gestuurd:",
				"{{#replaced_items}}- {{new_quantity}} × {{new_name}} in plaats van {{original_quantity}} × {{original_name}}", "{{/replaced_items}}{{#staff_note}}{{staff_note}}{{/staff_note}}"),
		},
		both: messageTexts{
			name: "Artikelen terugbetaald en vervangen", description: "Naar de klant wanneer bij het inpakken artikelen van de bestelling worden vervangen en terugbetaald.",
			subject: "Bestelling #{{order_number}}: wijzigingen in je bestelling",
			heading: "Wijzigingen in je bestelling",
			intro:   "Niet alles uit je bestelling #{{order_number}} was beschikbaar. We hebben enkele artikelen vervangen en betalen {{refund_total}} voor de andere terug via je oorspronkelijke betaalmethode.",
			text: joinLines("Hoi {{customer_first_name}}, niet alles uit je bestelling #{{order_number}} bij {{store_name}} was beschikbaar.",
				"Vervangen:", "{{#replaced_items}}- {{new_quantity}} × {{new_name}} in plaats van {{original_quantity}} × {{original_name}}", "{{/replaced_items}}Niet beschikbaar:",
				"{{#refunded_items}}- {{quantity}} × {{name}}: {{amount}}", "{{/refunded_items}}We betalen {{refund_total}} terug.{{#staff_note}}", "{{staff_note}}{{/staff_note}}"),
		},
	},
}
