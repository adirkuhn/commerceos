package messagecenter

import "github.com/adirkuhn/commerceos/domain/locale"

// shipmentTexts are the parcel messages besides "Order shipped" (#343),
// one per shipment stage. Each carries the carrier, the barcode and the
// tracking link.
type shipmentTexts struct {
	labelCreated, outForDelivery, pickupReady, delivered, problem messageTexts
}

// trackLine is the WhatsApp line with the parcel's carrier, barcode and
// link, each only when known.
func trackLine(track string) string {
	return "{{#tracking_barcode}}{{carrier}} · {{tracking_barcode}}\n{{/tracking_barcode}}{{#tracking_url}}" + track + ": {{tracking_url}}{{/tracking_url}}"
}

var shipmentTextsByLocale = map[locale.Locale]shipmentTexts{
	locale.English: {
		labelCreated: messageTexts{
			name: "Shipping label created", description: "Sent to the customer when the parcel's label is made, before the carrier has it. Off by default: the carrier usually has it within hours.",
			subject: "Order #{{order_number}} is ready to ship", heading: "Your order is ready to ship",
			intro: "We packed your order #{{order_number}} and made its {{carrier}} label. You can follow it once the carrier has it.",
			text:  joinLines("Hi {{customer_first_name}}, your order #{{order_number}} from {{store_name}} is packed and ready to ship.", trackLine("Track it")),
		},
		outForDelivery: messageTexts{
			name: "Out for delivery", description: "Sent to the customer when the carrier is out delivering the parcel. It says \"today\" only when the carrier's expected delivery time is today.",
			subject: "Order #{{order_number}} is out for delivery", heading: "{{#delivery_today}}Your order arrives today{{/delivery_today}}{{^delivery_today}}Your order is out for delivery{{/delivery_today}}",
			intro: "{{carrier}} is delivering your order #{{order_number}}{{#delivery_today}} today{{/delivery_today}}.",
			text:  joinLines("Hi {{customer_first_name}}, {{carrier}} is delivering your order #{{order_number}} from {{store_name}}{{#delivery_today}} today{{/delivery_today}}.", expectedLine(locale.English)+trackLine("Track it")),
		},
		pickupReady: messageTexts{
			name: "Ready at the pickup point", description: "Sent to the customer when the parcel is waiting at a pickup point.",
			subject: "Order #{{order_number}} is ready for pickup", heading: "Your order is waiting for you",
			intro: "Your order #{{order_number}} is at a {{carrier}} pickup point. Bring the barcode below to pick it up{{#pickup_name}}:{{/pickup_name}}{{^pickup_name}}; the tracking link shows where.{{/pickup_name}}",
			text:  joinLines("Hi {{customer_first_name}}, your order #{{order_number}} from {{store_name}} is waiting for you at a {{carrier}} pickup point.", "{{#pickup_name}}{{pickup_name}}, {{pickup_address}}\n{{/pickup_name}}"+trackLine("Where to pick it up")),
		},
		delivered: messageTexts{
			name: "Order delivered", description: "Sent to the customer when the parcel is delivered.",
			subject: "Order #{{order_number}} was delivered", heading: "Your order was delivered",
			intro: "{{carrier}} delivered your order #{{order_number}}. We hope you enjoy it!",
			text:  joinLines("Hi {{customer_first_name}}, your order #{{order_number}} from {{store_name}} was delivered. Enjoy!", trackLine("Details")),
		},
		problem: messageTexts{
			name: "Delivery problem", description: "Sent to the customer when the carrier sends the parcel back to the shop.",
			subject: "Order #{{order_number}}: a problem with the delivery", heading: "There is a problem with your delivery",
			intro: "{{carrier}} could not deliver your order #{{order_number}} and is sending it back to us. We will contact you about what happens next.",
			text:  joinLines("Hi {{customer_first_name}}, {{carrier}} could not deliver your order #{{order_number}} from {{store_name}} and is sending it back to us. We will contact you.", trackLine("Details")),
		},
	},
	locale.Portuguese: {
		labelCreated: messageTexts{
			name: "Etiqueta de envio criada", description: "Enviado ao cliente quando a etiqueta do pacote é feita, antes de a transportadora retirá-lo. Desligado por padrão: a transportadora costuma retirar em poucas horas.",
			subject: "Pedido #{{order_number}} pronto para envio", heading: "Seu pedido está pronto para envio",
			intro: "Embalamos seu pedido #{{order_number}} e fizemos a etiqueta da {{carrier}}. Você pode acompanhar assim que a transportadora retirar.",
			text:  joinLines("Olá {{customer_first_name}}, seu pedido #{{order_number}} da {{store_name}} está embalado e pronto para envio.", trackLine("Rastreie aqui")),
		},
		outForDelivery: messageTexts{
			name: "Saiu para entrega", description: "Enviado ao cliente quando a transportadora sai para entregar o pacote. Só diz \"hoje\" quando a previsão de entrega da transportadora é para hoje.",
			subject: "Pedido #{{order_number}} saiu para entrega", heading: "{{#delivery_today}}Seu pedido chega hoje{{/delivery_today}}{{^delivery_today}}Seu pedido saiu para entrega{{/delivery_today}}",
			intro: "A {{carrier}} {{#delivery_today}}entrega seu pedido #{{order_number}} hoje{{/delivery_today}}{{^delivery_today}}saiu para entregar seu pedido #{{order_number}}{{/delivery_today}}.",
			text:  joinLines("Olá {{customer_first_name}}, a {{carrier}} {{#delivery_today}}entrega hoje seu pedido #{{order_number}} da {{store_name}}{{/delivery_today}}{{^delivery_today}}saiu para entregar seu pedido #{{order_number}} da {{store_name}}{{/delivery_today}}.", expectedLine(locale.Portuguese)+trackLine("Rastreie aqui")),
		},
		pickupReady: messageTexts{
			name: "Pronto no ponto de retirada", description: "Enviado ao cliente quando o pacote está esperando num ponto de retirada.",
			subject: "Pedido #{{order_number}} pronto para retirada", heading: "Seu pedido está esperando por você",
			intro: "Seu pedido #{{order_number}} está num ponto de retirada da {{carrier}}. Leve o código abaixo para retirar{{#pickup_name}}:{{/pickup_name}}{{^pickup_name}}; o link de rastreio mostra onde.{{/pickup_name}}",
			text:  joinLines("Olá {{customer_first_name}}, seu pedido #{{order_number}} da {{store_name}} está esperando por você num ponto de retirada da {{carrier}}.", "{{#pickup_name}}{{pickup_name}}, {{pickup_address}}\n{{/pickup_name}}"+trackLine("Onde retirar")),
		},
		delivered: messageTexts{
			name: "Pedido entregue", description: "Enviado ao cliente quando o pacote é entregue.",
			subject: "Pedido #{{order_number}} entregue", heading: "Seu pedido foi entregue",
			intro: "A {{carrier}} entregou seu pedido #{{order_number}}. Esperamos que você goste!",
			text:  joinLines("Olá {{customer_first_name}}, seu pedido #{{order_number}} da {{store_name}} foi entregue. Aproveite!", trackLine("Detalhes")),
		},
		problem: messageTexts{
			name: "Problema na entrega", description: "Enviado ao cliente quando a transportadora devolve o pacote à loja.",
			subject: "Pedido #{{order_number}}: um problema na entrega", heading: "Houve um problema na sua entrega",
			intro: "A {{carrier}} não conseguiu entregar seu pedido #{{order_number}} e está devolvendo o pacote para nós. Vamos entrar em contato sobre o que fazer.",
			text:  joinLines("Olá {{customer_first_name}}, a {{carrier}} não conseguiu entregar seu pedido #{{order_number}} da {{store_name}} e está devolvendo o pacote para nós. Vamos entrar em contato.", trackLine("Detalhes")),
		},
	},
	locale.Dutch: {
		labelCreated: messageTexts{
			name: "Verzendlabel gemaakt", description: "Naar de klant zodra het label van het pakket is gemaakt, voordat de vervoerder het heeft. Standaard uit: de vervoerder heeft het meestal binnen een paar uur.",
			subject: "Bestelling #{{order_number}} is klaar voor verzending", heading: "Je bestelling is klaar voor verzending",
			intro: "We hebben je bestelling #{{order_number}} ingepakt en het {{carrier}}-label gemaakt. Je kunt hem volgen zodra de vervoerder hem heeft.",
			text:  joinLines("Hoi {{customer_first_name}}, je bestelling #{{order_number}} van {{store_name}} is ingepakt en klaar voor verzending.", trackLine("Volg hem hier")),
		},
		outForDelivery: messageTexts{
			name: "Onderweg naar je toe", description: "Naar de klant zodra de vervoerder het pakket komt bezorgen. Zegt alleen \"vandaag\" als de verwachte bezorgtijd van de vervoerder vandaag is.",
			subject: "Bestelling #{{order_number}} {{#delivery_today}}wordt vandaag bezorgd{{/delivery_today}}{{^delivery_today}}is onderweg naar je toe{{/delivery_today}}", heading: "{{#delivery_today}}Je bestelling komt vandaag{{/delivery_today}}{{^delivery_today}}Je bestelling is onderweg naar je toe{{/delivery_today}}",
			intro: "{{carrier}} bezorgt je bestelling #{{order_number}}{{#delivery_today}} vandaag{{/delivery_today}}.",
			text:  joinLines("Hoi {{customer_first_name}}, {{carrier}} bezorgt{{#delivery_today}} vandaag{{/delivery_today}} je bestelling #{{order_number}} van {{store_name}}.", expectedLine(locale.Dutch)+trackLine("Volg hem hier")),
		},
		pickupReady: messageTexts{
			name: "Klaar bij het afhaalpunt", description: "Naar de klant zodra het pakket bij een afhaalpunt ligt.",
			subject: "Bestelling #{{order_number}} ligt klaar om op te halen", heading: "Je bestelling ligt voor je klaar",
			intro: "Je bestelling #{{order_number}} ligt bij een afhaalpunt van {{carrier}}. Neem de code hieronder mee om hem op te halen{{#pickup_name}}:{{/pickup_name}}{{^pickup_name}}; de track & trace-link laat zien waar.{{/pickup_name}}",
			text:  joinLines("Hoi {{customer_first_name}}, je bestelling #{{order_number}} van {{store_name}} ligt voor je klaar bij een afhaalpunt van {{carrier}}.", "{{#pickup_name}}{{pickup_name}}, {{pickup_address}}\n{{/pickup_name}}"+trackLine("Waar ophalen")),
		},
		delivered: messageTexts{
			name: "Bestelling bezorgd", description: "Naar de klant zodra het pakket is bezorgd.",
			subject: "Bestelling #{{order_number}} is bezorgd", heading: "Je bestelling is bezorgd",
			intro: "{{carrier}} heeft je bestelling #{{order_number}} bezorgd. Veel plezier ermee!",
			text:  joinLines("Hoi {{customer_first_name}}, je bestelling #{{order_number}} van {{store_name}} is bezorgd. Veel plezier!", trackLine("Details")),
		},
		problem: messageTexts{
			name: "Probleem met de bezorging", description: "Naar de klant zodra de vervoerder het pakket terugstuurt naar de winkel.",
			subject: "Bestelling #{{order_number}}: een probleem met de bezorging", heading: "Er is een probleem met je bezorging",
			intro: "{{carrier}} kon je bestelling #{{order_number}} niet bezorgen en stuurt hem naar ons terug. We nemen contact met je op over wat er nu gebeurt.",
			text:  joinLines("Hoi {{customer_first_name}}, {{carrier}} kon je bestelling #{{order_number}} van {{store_name}} niet bezorgen en stuurt hem naar ons terug. We nemen contact met je op.", trackLine("Details")),
		},
	},
}
