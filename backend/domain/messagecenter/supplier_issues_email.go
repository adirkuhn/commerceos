package messagecenter

import "github.com/adirkuhn/commerceos/domain/locale"

// The supplier issues email (#409 phase 3) claims a purchase order's
// missing, damaged and lost items from the supplier, in the shop's
// language. A purchase order's page sends it; no rule does. The items come
// as three lists, each with a has_ flag so its heading shows once.
const (
	DefaultSupplierIssues = "supplier_issues"
	TriggerSupplierIssues = "procurement.supplier_issues.email"
	// SentWithPurchaseOrders marks a template a purchase order sends.
	SentWithPurchaseOrders = "purchase_orders"
	// CategorySuppliers is the emails to suppliers' category.
	CategorySuppliers Category = "suppliers"
)

var supplierIssueEmails = []documentEmail{
	{DefaultSupplierIssues, TriggerSupplierIssues, SentWithPurchaseOrders, CategorySuppliers},
}

// supplierIssueFields are one claimed item: how many, what (in the
// supplier's own words), their code for it, and for a missing item what
// was ordered and received, else the reason.
var supplierIssueFields = []Variable{
	text("quantity", 2), text("item", "Brigadeiro box 12"), text("supplier_code", "BR-12"),
	text("ordered", 10), text("received", 8), text("reason", "Crushed box"),
}

func issueList(name string) Variable {
	return Variable{Name: name, Type: VariableList, Fields: supplierIssueFields}
}

// The supplier is an outside address typed in, like a customer's: no
// staff recipients.
var supplierIssueTriggers = []Trigger{
	{Subject: TriggerSupplierIssues, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithPurchaseOrders, EventVariables: []Variable{
		text("supplier_name", "Doces Ltda"), text("po_ref", "#1A2B3C4D"), text("order_date", "20-09-2026"),
		text("has_missing", true), issueList("missing_items"),
		text("has_damaged", true), issueList("damaged_items"),
		text("has_lost", false), issueList("lost_items"),
	}},
}

// supplierIssueText is the supplier issues email's words in one language.
type supplierIssueText struct {
	name, description, subject, hello, intro, yourCode, orderedReceived, closing, signOff string
	missing, damaged, lost                                                                string
}

var supplierIssueTexts = map[locale.Locale]supplierIssueText{
	locale.English: {
		name: "Supplier issues", description: "Sent from a purchase order's page to claim its missing, damaged and lost items from the supplier.",
		subject: "Problems with purchase order {{po_ref}}", hello: "Hello",
		intro:    "We found these problems with purchase order {{po_ref}} of {{order_date}}:",
		yourCode: "your code", orderedReceived: "ordered {{ordered}}, received {{received}}",
		closing: "Please send us a credit note or the replacement items.", signOff: "Kind regards",
		missing: "Missing", damaged: "Damaged", lost: "Lost",
	},
	locale.Dutch: {
		name: "Problemen bij de leverancier", description: "Verstuurd vanaf de pagina van een inkooporder om ontbrekende, beschadigde en verloren artikelen bij de leverancier te claimen.",
		subject: "Problemen met inkooporder {{po_ref}}", hello: "Beste",
		intro:    "We vonden deze problemen bij inkooporder {{po_ref}} van {{order_date}}:",
		yourCode: "uw code", orderedReceived: "besteld {{ordered}}, ontvangen {{received}}",
		closing: "Wilt u ons een creditnota of de vervangende artikelen sturen?", signOff: "Met vriendelijke groet",
		missing: "Ontbreekt", damaged: "Beschadigd", lost: "Verloren",
	},
	locale.Portuguese: {
		name: "Problemas com o fornecedor", description: "Enviado da página de um pedido de compra para reclamar ao fornecedor os itens faltando, danificados e perdidos.",
		subject: "Problemas com o pedido de compra {{po_ref}}", hello: "Olá",
		intro:    "Encontramos estes problemas no pedido de compra {{po_ref}} de {{order_date}}:",
		yourCode: "seu código", orderedReceived: "pedido {{ordered}}, recebido {{received}}",
		closing: "Por favor, envie uma nota de crédito ou os itens de reposição.", signOff: "Atenciosamente",
		missing: "Faltando", damaged: "Danificado", lost: "Perdido",
	},
}

// supplierGreeting greets the supplier by name, or without one.
func supplierGreeting(hello string) string {
	return hello + "{{#supplier_name}} {{supplier_name}}{{/supplier_name}},"
}

// issueDetail is a line's end: what was ordered and received for a
// missing item, else the reason.
func issueDetail(kind string, t supplierIssueText) string {
	if kind == "missing" {
		return " — " + t.orderedReceived
	}
	return "{{#reason}} — {{reason}}{{/reason}}"
}

func issueLine(kind string, t supplierIssueText) string {
	return "{{quantity}} × {{item}}{{#supplier_code}} (" + t.yourCode + " {{supplier_code}}){{/supplier_code}}" + issueDetail(kind, t)
}

// supplierIssueContent is the email's HTML content and its plain text --
// the text the purchase order's page offers to change.
func supplierIssueContent(t supplierIssueText) (content, plain string) {
	content = heading(t.subject) + paragraph(t.intro)
	plain = supplierGreeting(t.hello) + "\n\n" + t.intro
	for _, g := range []struct{ kind, label string }{{"missing", t.missing}, {"damaged", t.damaged}, {"lost", t.lost}} {
		list := g.kind + "_items"
		content += "{{#has_" + g.kind + "}}" + `<p style="margin:0 0 4px;font-weight:bold">` + g.label + "</p>\n" +
			`<ul style="margin:0 0 16px;padding-left:20px">{{#` + list + `}}<li>` + issueLine(g.kind, t) + "</li>{{/" + list + "}}</ul>\n{{/has_" + g.kind + "}}"
		plain += "{{#has_" + g.kind + "}}\n\n" + g.label + "{{#" + list + "}}\n- " + issueLine(g.kind, t) + "{{/" + list + "}}{{/has_" + g.kind + "}}"
	}
	content += paragraph(t.closing) + paragraph(t.signOff+",<br>{{store_name}}")
	plain += "\n\n" + t.closing + "\n\n" + t.signOff + "\n{{store_name}}"
	return content, plain
}

// supplierIssueDefaults is the supplier issues email in lang.
func supplierIssueDefaults(lang locale.Locale, layout layoutTexts) []DefaultTemplate {
	t, ok := supplierIssueTexts[lang]
	if !ok {
		t = supplierIssueTexts[locale.English]
	}
	layout.greeting = supplierGreeting(t.hello)
	content, plain := supplierIssueContent(t)
	e := supplierIssueEmails[0]
	return []DefaultTemplate{selfSentDefault(e, t.name, t.description, t.subject, emailLayout(layout, content), plain)}
}
