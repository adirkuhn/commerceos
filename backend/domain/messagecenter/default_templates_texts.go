package messagecenter

import "github.com/adirkuhn/commerceos/domain/locale"

// layoutTexts are the labels the default email blocks share.
type layoutTexts struct {
	greeting, order, product, quantity, total, subtotal, shipping, orderTotal, shippingTo, track string
	// expected says when the parcel is expected (#387).
	expected string
	// pickupMap is the pickup point's map link (#407).
	pickupMap string
	// changes are the packing changes messages' labels (filled from
	// itemsChangedTextsByLocale).
	changes changesLabels
	// refund are the refund messages' labels (filled from
	// refundTextsByLocale).
	refund refundLabels
}

// messageTexts are one default's own texts; text is the WhatsApp/SMS body.
type messageTexts struct {
	name, description, subject, heading, intro, text string
}

type defaultTexts struct {
	stockDescription                             string
	layout                                       layoutTexts
	orderConfirmation, orderStatus, orderShipped messageTexts
	// refund are the refund messages (filled from refundTextsByLocale).
	refund refundTexts
	// changes are the packing changes messages (filled from
	// itemsChangedTextsByLocale).
	changes itemsChangedTexts
	// shipment are the parcel messages (filled from shipmentTextsByLocale).
	shipment shipmentTexts
}

var defaultTextsByLocale = map[locale.Locale]defaultTexts{
	locale.English: {
		stockDescription: "Daily email to your team listing products that expire soon, with photo, quantity, date and price.",
		layout: layoutTexts{
			greeting: "Hi {{customer_first_name}},", order: "Order", product: "Product", quantity: "Qty", total: "Total",
			subtotal: "Subtotal", shipping: "Shipping", orderTotal: "Total", shippingTo: "Shipping to", track: "Track your package",
			expected:  expectedDeliveryByLocale[locale.English],
			pickupMap: "Show on the map",
		},
		orderConfirmation: messageTexts{
			name: "Order confirmation", description: "Sent to the customer when they place an order in your store: items, totals and shipping address.", subject: "Order #{{order_number}} confirmed",
			heading: "Thank you for your order!",
			intro:   "We received your order #{{order_number}} and will start preparing it right away.",
			text: joinLines("Hi {{customer_first_name}}, thank you for your order #{{order_number}} at {{store_name}}!",
				"Total: {{order_total}}. We'll let you know when it ships."),
		},
		orderStatus: messageTexts{
			name: "Order status update", description: "Sent to the customer each time their order changes status (processing, shipped, completed…).", subject: "Order #{{order_number}}: {{order_status_label}}",
			heading: "Your order is now: {{order_status_label}}",
			intro:   "The status of your order #{{order_number}} changed to {{order_status_label}}.",
			text:    "Hi {{customer_first_name}}, your order #{{order_number}} at {{store_name}} is now: {{order_status_label}}.",
		},
		orderShipped: messageTexts{
			name: "Order shipped", description: "Sent to the customer when the carrier picks up the parcel, with the track & trace button.", subject: "Order #{{order_number}} is on its way",
			heading: "Your order is on its way!",
			intro:   "Good news: your order #{{order_number}} has been handed to {{carrier}}.",
			text: joinLines("Hi {{customer_first_name}}, your order #{{order_number}} from {{store_name}} is on its way with {{carrier}}.",
				expectedLine(locale.English)+"Track it here: {{tracking_url}}"),
		},
	},
	locale.Portuguese: {
		stockDescription: "E-mail diário para sua equipe com os produtos que vencem em breve: foto, quantidade, data e preço.",
		layout: layoutTexts{
			greeting: "Olá {{customer_first_name}},", order: "Pedido", product: "Produto", quantity: "Qtd", total: "Total",
			subtotal: "Subtotal", shipping: "Frete", orderTotal: "Total", shippingTo: "Entregar em", track: "Rastrear seu pacote",
			expected:  expectedDeliveryByLocale[locale.Portuguese],
			pickupMap: "Ver no mapa",
		},
		orderConfirmation: messageTexts{
			name: "Confirmação do pedido", description: "Enviado ao cliente quando ele faz um pedido na sua loja: itens, totais e endereço de entrega.", subject: "Pedido #{{order_number}} confirmado",
			heading: "Obrigado pelo seu pedido!",
			intro:   "Recebemos seu pedido #{{order_number}} e já vamos começar a prepará-lo.",
			text: joinLines("Olá {{customer_first_name}}, obrigado pelo seu pedido #{{order_number}} na {{store_name}}!",
				"Total: {{order_total}}. Avisaremos quando ele for enviado."),
		},
		orderStatus: messageTexts{
			name: "Atualização do pedido", description: "Enviado ao cliente sempre que o pedido muda de status (em processamento, enviado, concluído…).", subject: "Pedido #{{order_number}}: {{order_status_label}}",
			heading: "Seu pedido agora está: {{order_status_label}}",
			intro:   "O status do seu pedido #{{order_number}} mudou para {{order_status_label}}.",
			text:    "Olá {{customer_first_name}}, seu pedido #{{order_number}} na {{store_name}} agora está: {{order_status_label}}.",
		},
		orderShipped: messageTexts{
			name: "Pedido enviado", description: "Enviado ao cliente quando a transportadora retira o pacote, com o botão de rastreio.", subject: "Pedido #{{order_number}} está a caminho",
			heading: "Seu pedido está a caminho!",
			intro:   "Boa notícia: seu pedido #{{order_number}} foi entregue à {{carrier}}.",
			text: joinLines("Olá {{customer_first_name}}, seu pedido #{{order_number}} da {{store_name}} está a caminho com a {{carrier}}.",
				expectedLine(locale.Portuguese)+"Rastreie aqui: {{tracking_url}}"),
		},
	},
	locale.Dutch: {
		stockDescription: "Dagelijkse e-mail aan je team met producten die bijna verlopen: foto, aantal, datum en prijs.",
		layout: layoutTexts{
			greeting: "Hoi {{customer_first_name}},", order: "Bestelling", product: "Product", quantity: "Aantal", total: "Totaal",
			subtotal: "Subtotaal", shipping: "Verzending", orderTotal: "Totaal", shippingTo: "Verzenden naar", track: "Volg je pakket",
			expected:  expectedDeliveryByLocale[locale.Dutch],
			pickupMap: "Bekijk op de kaart",
		},
		orderConfirmation: messageTexts{
			name: "Orderbevestiging", description: "Naar de klant zodra die een bestelling plaatst in je winkel: artikelen, totalen en verzendadres.", subject: "Bestelling #{{order_number}} bevestigd",
			heading: "Bedankt voor je bestelling!",
			intro:   "We hebben je bestelling #{{order_number}} ontvangen en gaan hem meteen klaarmaken.",
			text: joinLines("Hoi {{customer_first_name}}, bedankt voor je bestelling #{{order_number}} bij {{store_name}}!",
				"Totaal: {{order_total}}. We laten je weten wanneer hij verzonden is."),
		},
		orderStatus: messageTexts{
			name: "Statusupdate bestelling", description: "Naar de klant telkens als de status van de bestelling verandert (in behandeling, verzonden, afgerond…).", subject: "Bestelling #{{order_number}}: {{order_status_label}}",
			heading: "Je bestelling is nu: {{order_status_label}}",
			intro:   "De status van je bestelling #{{order_number}} is gewijzigd naar {{order_status_label}}.",
			text:    "Hoi {{customer_first_name}}, je bestelling #{{order_number}} bij {{store_name}} is nu: {{order_status_label}}.",
		},
		orderShipped: messageTexts{
			name: "Bestelling verzonden", description: "Naar de klant zodra de vervoerder het pakket ophaalt, met de track & trace-knop.", subject: "Bestelling #{{order_number}} is onderweg",
			heading: "Je bestelling is onderweg!",
			intro:   "Goed nieuws: je bestelling #{{order_number}} is overgedragen aan {{carrier}}.",
			text: joinLines("Hoi {{customer_first_name}}, je bestelling #{{order_number}} van {{store_name}} is onderweg met {{carrier}}.",
				expectedLine(locale.Dutch)+"Volg hem hier: {{tracking_url}}"),
		},
	},
}
