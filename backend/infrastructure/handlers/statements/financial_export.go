package statements

import (
	"fmt"
	"strings"

	"github.com/adirkuhn/commerceos/domain/statements"
)

// financialTexts are the labels of the cash flow, revenue and costs,
// party and VAT-by-code files, merged into texts.
var financialTexts = map[string]map[string]string{
	"en": {
		"cashFlow": "Cash flow", "opening": "Opening balance", "closing": "Closing balance", "in": "In", "out": "Out",
		"cash.customers": "Customers", "cash.suppliers": "Suppliers", "cash.revenue": "Revenue", "cash.expenses": "Expenses",
		"cash.vat": "VAT", "cash.investing": "Investments", "cash.financing": "Financing", "cash.transfers": "Transfers between own accounts",
		"cash.unmatched": "Not matched yet", "cash.other": "Other", "allAccounts": "All cash and bank accounts",
		"revenueAndCosts": "Revenue and costs", "lastYear": "Previous year",
		"customers": "Revenue per customer", "suppliers": "Costs per supplier", "unknownParty": "(removed)",
		"vatByCode": "VAT per code", "base": "Turnover or costs", "owed": "VAT owed", "reclaim": "VAT to reclaim",
		"rate": "Rate", "boxes": "Boxes",
		"doc.invoice": "Invoice", "doc.incoming_document": "Purchase", "doc.journal_entry": "Journal entry",
		"q": "Q",
	},
	"nl": {
		"cashFlow": "Kasstroomoverzicht", "opening": "Beginsaldo", "closing": "Eindsaldo", "in": "Ontvangen", "out": "Betaald",
		"cash.customers": "Klanten", "cash.suppliers": "Leveranciers", "cash.revenue": "Omzet", "cash.expenses": "Kosten",
		"cash.vat": "Btw", "cash.investing": "Investeringen", "cash.financing": "Financiering", "cash.transfers": "Overboekingen tussen eigen rekeningen",
		"cash.unmatched": "Nog niet gekoppeld", "cash.other": "Overig", "allAccounts": "Alle kas- en bankrekeningen",
		"revenueAndCosts": "Omzet en kosten", "lastYear": "Vorig jaar",
		"customers": "Omzet per klant", "suppliers": "Kosten per leverancier", "unknownParty": "(verwijderd)",
		"vatByCode": "Btw per code", "base": "Omzet of kosten", "owed": "Btw verschuldigd", "reclaim": "Btw terug te vorderen",
		"rate": "Tarief", "boxes": "Rubrieken",
		"doc.invoice": "Factuur", "doc.incoming_document": "Inkoop", "doc.journal_entry": "Memoriaalboeking",
		"q": "K",
	},
	"pt-BR": {
		"cashFlow": "Fluxo de caixa", "opening": "Saldo inicial", "closing": "Saldo final", "in": "Entradas", "out": "Saídas",
		"cash.customers": "Clientes", "cash.suppliers": "Fornecedores", "cash.revenue": "Receitas", "cash.expenses": "Despesas",
		"cash.vat": "IVA", "cash.investing": "Investimentos", "cash.financing": "Financiamento", "cash.transfers": "Transferências entre contas próprias",
		"cash.unmatched": "Ainda não conciliado", "cash.other": "Outros", "allAccounts": "Todas as contas de caixa e banco",
		"revenueAndCosts": "Receitas e custos", "lastYear": "Ano anterior",
		"customers": "Receita por cliente", "suppliers": "Custos por fornecedor", "unknownParty": "(removido)",
		"vatByCode": "IVA por código", "base": "Receita ou custos", "owed": "IVA devido", "reclaim": "IVA a recuperar",
		"rate": "Alíquota", "boxes": "Campos",
		"doc.invoice": "Fatura", "doc.incoming_document": "Compra", "doc.journal_entry": "Lançamento manual",
		"q": "T",
	},
}

func init() {
	for lang, m := range financialTexts {
		for k, v := range m {
			texts[lang][k] = v
		}
	}
}

func rangeText(r statements.Range) string { return dayText(r.From) + " - " + dayText(r.To) }

// cashFlowReport lists each account's opening balance, its money in and
// out per category and its closing balance, then all accounts together.
func cashFlowReport(cf statements.CashFlow, lang string) report {
	l := labelsFor(lang)
	r := report{title: l["cashFlow"], subtitle: l["period"] + " " + rangeText(cf.Range), lang: lang,
		columns: []string{l["in"], l["out"], l["total"]}}
	add := func(a statements.CashAccount, name string) {
		r.lines = append(r.lines, line{code: a.Code, label: name, kind: "heading"},
			line{label: l["opening"], amounts: []int64{0, 0, a.Opening}, kind: "group"})
		for _, ln := range a.Lines {
			r.lines = append(r.lines, line{label: l["cash."+string(ln.Category)], amounts: []int64{ln.In, ln.Out, ln.In - ln.Out}})
		}
		r.lines = append(r.lines, line{label: l["closing"], amounts: []int64{a.In, a.Out, a.Closing}, kind: "total"})
	}
	for _, a := range cf.Accounts {
		add(a, a.Name)
	}
	if len(cf.Accounts) > 1 {
		add(cf.Total, l["allAccounts"])
	}
	return r
}

func bucketText(b statements.Range, g statements.Grain, l map[string]string) string {
	if g == statements.Quarter {
		return fmt.Sprintf("%s%d %d", l["q"], (int(b.From.Month())-1)/3+1, b.From.Year())
	}
	return b.From.Format("01-2006")
}

// trendReport has a column per bucket and the total, then -- when
// compared -- the previous year's total.
func trendReport(t statements.Trend, lang string) report {
	l := labelsFor(lang)
	n := len(t.Buckets)
	r := report{title: l["revenueAndCosts"], lang: lang}
	if n > 0 {
		r.subtitle = l["period"] + " " + rangeText(statements.Range{From: t.Buckets[0].From, To: t.Buckets[n-1].To})
	}
	for _, b := range t.Buckets {
		r.columns = append(r.columns, bucketText(b, t.Grain, l))
	}
	r.columns = append(r.columns, l["total"])
	compared := len(t.Compare) > 0
	if compared {
		r.columns = append(r.columns, l["lastYear"])
	}
	row := func(in []int64) []int64 {
		out := make([]int64, 0, n+2)
		var cur, prev int64
		for i, v := range in {
			if i < n {
				out = append(out, v)
				cur += v
			} else {
				prev += v
			}
		}
		out = append(out, cur)
		if compared {
			out = append(out, prev)
		}
		return out
	}
	for _, s := range t.Sections {
		r.lines = append(r.lines, line{label: l[string(s.Type)], kind: "heading"})
		for _, g := range s.Groups {
			if g.Heading.Name != "" && len(s.Groups) > 1 {
				r.lines = append(r.lines, line{label: g.Heading.Name, kind: "group"})
			}
			for _, rw := range g.Rows {
				r.lines = append(r.lines, line{code: rw.Code, label: rw.Name, amounts: row(rw.Amounts)})
			}
		}
		r.lines = append(r.lines, line{label: l["total"] + " " + strings.ToLower(l[string(s.Type)]), amounts: row(s.Totals), kind: "total"})
	}
	r.lines = append(r.lines, line{label: l["grossMargin"], amounts: row(t.GrossMargin), kind: "total"},
		line{label: l["netResult"], amounts: row(t.Result), kind: "grand"})
	return r
}

// partyReport lists each customer or supplier with its documents.
func partyReport(p statements.PartyReport, lang string) report {
	l := labelsFor(lang)
	r := report{title: l[string(p.Side)], subtitle: l["period"] + " " + rangeText(p.Range), lang: lang, columns: []string{l["total"]}}
	for _, pt := range p.Parties {
		name := pt.Name
		if name == "" {
			name = l["unknownParty"]
		}
		r.lines = append(r.lines, line{label: name, amounts: []int64{pt.Amount}, kind: "group"})
		for _, d := range pt.Documents {
			label := l["doc."+d.Type]
			if label == "" {
				label = d.Type
			}
			r.lines = append(r.lines, line{code: dayText(d.Date), label: label, amounts: []int64{d.Amount}})
		}
	}
	r.lines = append(r.lines, line{label: l["total"], amounts: []int64{p.Total}, kind: "grand"})
	return r
}

// vatByCodeReport has a line per VAT code: its rate and boxes, then the
// turnover or costs, the VAT owed and the VAT to reclaim.
func vatByCodeReport(v statements.VATByCode, lang string) report {
	l := labelsFor(lang)
	r := report{title: l["vatByCode"], subtitle: l["period"] + " " + rangeText(v.Range), lang: lang,
		columns: []string{l["base"], l["owed"], l["reclaim"]}}
	for _, row := range v.Rows {
		code := fmt.Sprintf("%d,%02d%%", row.Code.RateBasisPoints/100, row.Code.RateBasisPoints%100)
		if lang == "en" {
			code = strings.Replace(code, ",", ".", 1)
		}
		name := row.Code.Name
		if row.Code.Country != "" {
			name = row.Code.Country + " " + name
		} else if len(row.Code.Boxes) > 0 {
			name += " (" + strings.Join(row.Code.Boxes, ", ") + ")"
		}
		r.lines = append(r.lines, line{code: code, label: name, amounts: []int64{row.Base, row.Owed, row.Reclaim}})
	}
	r.lines = append(r.lines, line{label: l["total"], amounts: []int64{0, v.Owed, v.Reclaim}, kind: "grand"})
	return r
}
