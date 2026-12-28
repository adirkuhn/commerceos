package messagecenter

import (
	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

// The staff alerts as a product runs low or out of stock (#341), once per
// crossing (see TriggerProductStockLow, TriggerProductStockOut).
const (
	TriggerProductStockLow = "inventory.product_stock.low_reached"
	TriggerProductStockOut = "inventory.product_stock.out_reached"
)

type stockAlertText struct {
	name, description, subject, heading, intro, open string
}

type stockAlertTexts struct {
	low, out stockAlertText
	// product, sku, quantity and threshold are the table's labels.
	product, sku, quantity, threshold string
}

var stockAlertTextsByLocale = map[locale.Locale]stockAlertTexts{
	locale.English: {
		low: stockAlertText{name: "Product low in stock", description: "Sent to your team when a product's stock falls to its low stock line, once until it is restocked above it.",
			subject: "Low stock: {{product_name}} ({{quantity}} left)", heading: "{{product_name}} is low in stock",
			intro: "Only {{quantity}} left, at or below its low stock line of {{threshold}}. Time to reorder.", open: "Open the product"},
		out: stockAlertText{name: "Product out of stock", description: "Sent to your team when a product's stock reaches 0, once until it is restocked.",
			subject: "Out of stock: {{product_name}}", heading: "{{product_name}} is out of stock",
			intro: "Its stock is at {{quantity}}: it can no longer be sold from stock.", open: "Open the product"},
		product: "Product", sku: "SKU", quantity: "In stock", threshold: "Low stock line",
	},
	locale.Portuguese: {
		low: stockAlertText{name: "Produto com estoque baixo", description: "Enviado à sua equipe quando o estoque de um produto chega à linha de estoque baixo, uma vez até ser reposto acima dela.",
			subject: "Estoque baixo: {{product_name}} (restam {{quantity}})", heading: "{{product_name}} está com estoque baixo",
			intro: "Restam só {{quantity}}, na linha de estoque baixo de {{threshold}} ou abaixo. Hora de repor.", open: "Abrir o produto"},
		out: stockAlertText{name: "Produto sem estoque", description: "Enviado à sua equipe quando o estoque de um produto chega a 0, uma vez até ser reposto.",
			subject: "Sem estoque: {{product_name}}", heading: "{{product_name}} está sem estoque",
			intro: "O estoque está em {{quantity}}: não dá mais para vender do estoque.", open: "Abrir o produto"},
		product: "Produto", sku: "SKU", quantity: "Em estoque", threshold: "Linha de estoque baixo",
	},
	locale.Dutch: {
		low: stockAlertText{name: "Product bijna op", description: "Naar je team wanneer de voorraad van een product op of onder de grens voor lage voorraad komt, één keer tot het weer boven die grens is aangevuld.",
			subject: "Lage voorraad: {{product_name}} (nog {{quantity}})", heading: "{{product_name}} is bijna op",
			intro: "Nog maar {{quantity}} over, op of onder de grens voor lage voorraad van {{threshold}}. Tijd om bij te bestellen.", open: "Open het product"},
		out: stockAlertText{name: "Product uitverkocht", description: "Naar je team wanneer de voorraad van een product op 0 komt, één keer tot het weer is aangevuld.",
			subject: "Uitverkocht: {{product_name}}", heading: "{{product_name}} is uitverkocht",
			intro: "De voorraad staat op {{quantity}}: het kan niet meer uit voorraad verkocht worden.", open: "Open het product"},
		product: "Product", sku: "SKU", quantity: "Op voorraad", threshold: "Grens lage voorraad",
	},
}

// defaultStockAlerts are the low and out of stock alerts in lang, email
// to the stock category's recipients.
func defaultStockAlerts(lang locale.Locale) []DefaultTemplate {
	t, ok := stockAlertTextsByLocale[lang]
	if !ok {
		t = stockAlertTextsByLocale[locale.English]
	}
	one := func(key, trigger string, m stockAlertText) DefaultTemplate {
		body := `<div style="font-family:Arial,sans-serif;color:#222">
<h2 style="margin:0 0 8px">` + m.heading + `</h2>
<p>` + m.intro + `</p>
<table style="border-collapse:collapse;font-size:14px;margin:0 0 16px">
<tr>{{#image_url}}<td rowspan="4" style="padding:0 16px 0 0;vertical-align:top"><img src="{{image_url}}" alt="" width="96" height="96" style="display:block;width:96px;height:96px;object-fit:cover;border-radius:6px"></td>{{/image_url}}<td style="padding:4px 12px 4px 0;color:#777">` + t.product + `</td><td style="padding:4px 0">{{product_name}}</td></tr>
<tr><td style="padding:4px 12px 4px 0;color:#777">` + t.sku + `</td><td style="padding:4px 0;font-family:monospace">{{sku}}</td></tr>
<tr><td style="padding:4px 12px 4px 0;color:#777">` + t.quantity + `</td><td style="padding:4px 0"><strong>{{quantity}}</strong></td></tr>
<tr><td style="padding:4px 12px 4px 0;color:#777">` + t.threshold + `</td><td style="padding:4px 0">{{threshold}}</td></tr>
</table>
{{#product_url}}<p><a href="{{product_url}}" style="display:inline-block;background-color:#1f2937;color:#ffffff;text-decoration:none;padding:10px 18px;border-radius:6px;font-weight:bold">` + m.open + `</a></p>{{/product_url}}
</div>`
		return DefaultTemplate{
			Key: key, TriggerSubject: trigger, Description: m.description,
			Template: MessageTemplate{Name: m.name, Category: CategoryStockInfo, Channels: []messaging.Channel{messaging.ChannelEmail},
				Subject: m.subject, Body: body, DefaultKey: key, Enabled: true},
			Rule: defaultRule(m.name, trigger, nil),
		}
	}
	return []DefaultTemplate{
		one(DefaultProductStockLow, TriggerProductStockLow, t.low),
		one(DefaultProductStockOut, TriggerProductStockOut, t.out),
	}
}
