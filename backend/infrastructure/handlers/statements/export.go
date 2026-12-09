package statements

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	appstatements "github.com/adirkuhn/commerceos/application/statements"
	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/domain/stockbooks"
)

// texts are the reports' labels per file language: a file is a document
// and follows its own language, not the screen's.
var texts = map[string]map[string]string{
	"en": {
		"stockValuation": "Stock valuation", "sku": "SKU", "unitCost": "Unit cost", "value": "Value", "booked": "Stock account", "difference": "Difference", "unvalued": "Without a cost price", "balanceSheet": "Balance sheet", "profitAndLoss": "Profit and loss", "debtors": "Ageing of debtors", "creditors": "Ageing of creditors",
		"assets": "Assets", "liabilities": "Equity and liabilities", "result": "Result for the period", "totalAssets": "Total assets",
		"totalLiabilities": "Total equity and liabilities", "grossMargin": "Gross margin", "netResult": "Net result",
		"code": "Account", "name": "Name", "total": "Total", "asOf": "As of", "period": "Period", "party": "Customer or supplier",
		"document": "Document", "date": "Date", "due": "Due", "days": "Days", "open": "Open", "noParty": "(none)",
		"fixed_assets": "Fixed assets", "current_assets": "Current assets", "liquid_assets": "Cash and bank", "equity": "Equity",
		"provisions": "Provisions", "long_term_liabilities": "Long-term liabilities", "current_liabilities": "Current liabilities",
		"revenue": "Revenue", "cost_of_sales": "Cost of sales", "expenses": "Expenses", "financial": "Financial income and expenses", "taxes": "Taxes",
		"b0": "0-30 days", "b1": "31-60 days", "b2": "61-90 days", "b3": "Over 90 days",
	},
	"nl": {
		"stockValuation": "Voorraadwaardering", "sku": "Artikel", "unitCost": "Kostprijs", "value": "Waarde", "booked": "Voorraadrekening", "difference": "Verschil", "unvalued": "Zonder kostprijs", "balanceSheet": "Balans", "profitAndLoss": "Winst- en verliesrekening", "debtors": "Ouderdomsanalyse debiteuren", "creditors": "Ouderdomsanalyse crediteuren",
		"assets": "Activa", "liabilities": "Passiva", "result": "Resultaat lopend boekjaar", "totalAssets": "Totaal activa",
		"totalLiabilities": "Totaal passiva", "grossMargin": "Brutomarge", "netResult": "Nettoresultaat",
		"code": "Rekening", "name": "Naam", "total": "Totaal", "asOf": "Per", "period": "Periode", "party": "Klant of leverancier",
		"document": "Document", "date": "Datum", "due": "Vervalt", "days": "Dagen", "open": "Open", "noParty": "(geen)",
		"fixed_assets": "Vaste activa", "current_assets": "Vlottende activa", "liquid_assets": "Liquide middelen", "equity": "Eigen vermogen",
		"provisions": "Voorzieningen", "long_term_liabilities": "Langlopende schulden", "current_liabilities": "Kortlopende schulden",
		"revenue": "Omzet", "cost_of_sales": "Kostprijs van de omzet", "expenses": "Bedrijfskosten", "financial": "Financiële baten en lasten", "taxes": "Belastingen",
		"b0": "0-30 dagen", "b1": "31-60 dagen", "b2": "61-90 dagen", "b3": "Meer dan 90 dagen",
	},
	"pt-BR": {
		"stockValuation": "Avaliação do estoque", "sku": "SKU", "unitCost": "Custo unitário", "value": "Valor", "booked": "Conta de estoque", "difference": "Diferença", "unvalued": "Sem preço de custo", "balanceSheet": "Balanço patrimonial", "profitAndLoss": "Demonstração do resultado", "debtors": "Antiguidade de contas a receber", "creditors": "Antiguidade de contas a pagar",
		"assets": "Ativo", "liabilities": "Passivo e patrimônio líquido", "result": "Resultado do período", "totalAssets": "Total do ativo",
		"totalLiabilities": "Total do passivo e patrimônio líquido", "grossMargin": "Margem bruta", "netResult": "Resultado líquido",
		"code": "Conta", "name": "Nome", "total": "Total", "asOf": "Em", "period": "Período", "party": "Cliente ou fornecedor",
		"document": "Documento", "date": "Data", "due": "Vencimento", "days": "Dias", "open": "Em aberto", "noParty": "(nenhum)",
		"fixed_assets": "Ativo imobilizado", "current_assets": "Ativo circulante", "liquid_assets": "Caixa e bancos", "equity": "Patrimônio líquido",
		"provisions": "Provisões", "long_term_liabilities": "Passivo não circulante", "current_liabilities": "Passivo circulante",
		"revenue": "Receita", "cost_of_sales": "Custo das vendas", "expenses": "Despesas", "financial": "Receitas e despesas financeiras", "taxes": "Impostos",
		"b0": "0-30 dias", "b1": "31-60 dias", "b2": "61-90 dias", "b3": "Mais de 90 dias",
	},
}

func labelsFor(lang string) map[string]string {
	if l, ok := texts[lang]; ok {
		return l
	}
	return texts["nl"]
}

// amountText writes minor units with two decimals, in the file's
// language's separators.
func amountText(minor int64, lang string) string {
	neg := minor < 0
	if neg {
		minor = -minor
	}
	whole := strconv.FormatInt(minor/100, 10)
	group, dec := ".", ","
	if lang == "en" {
		group, dec = ",", "."
	}
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteString(group)
		}
		b.WriteRune(r)
	}
	out := fmt.Sprintf("%s%s%02d", b.String(), dec, minor%100)
	if neg {
		out = "-" + out
	}
	return out
}

// plain is minor units as a decimal number for a spreadsheet.
func plain(minor int64) string {
	neg := ""
	if minor < 0 {
		neg, minor = "-", -minor
	}
	return fmt.Sprintf("%s%d.%02d", neg, minor/100, minor%100)
}

func dayText(t time.Time) string { return t.Format("02-01-2006") }

// monthNames are the months' short names, quarterNames how a quarter is
// written, per file language.
var (
	monthNames = map[string][12]string{
		"en":    {"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"},
		"nl":    {"jan", "feb", "mrt", "apr", "mei", "jun", "jul", "aug", "sep", "okt", "nov", "dec"},
		"pt-BR": {"jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"},
	}
	quarterNames = map[string]string{"en": "Q%d %d", "nl": "K%d %d", "pt-BR": "%dº tri %d"}
)

// columnText names a period's column: a whole month, quarter or year by
// its name, any other period by its first and last day.
func columnText(r statements.Range, lang string) string {
	if _, ok := monthNames[lang]; !ok {
		lang = "nl"
	}
	from, to := r.From, r.To
	last := func(months int) bool { return from.AddDate(0, months, -1).Equal(to) }
	switch {
	case from.Day() != 1:
	case last(1):
		return fmt.Sprintf("%s %d", monthNames[lang][from.Month()-1], from.Year())
	case last(3) && (from.Month()-1)%3 == 0:
		return fmt.Sprintf(quarterNames[lang], (from.Month()-1)/3+1, from.Year())
	case last(12) && from.Month() == time.January:
		return strconv.Itoa(from.Year())
	}
	return dayText(from) + " - " + dayText(to)
}

// line is one row of a report: a label, an optional account code and
// one amount per column; kind styles it.
type line struct {
	code, label string
	amounts     []int64
	kind        string // "", "heading", "group", "total", "grand"
}

// report is a statement laid out as lines under column headings.
type report struct {
	title, subtitle string
	lang            string
	columns         []string
	lines           []line
}

func sectionLines(l map[string]string, ss []statements.Section) []line {
	var out []line
	for _, s := range ss {
		out = append(out, line{label: l[string(s.Type)], kind: "heading"})
		for _, g := range s.Groups {
			if g.Heading.Name != "" && len(s.Groups) > 1 {
				out = append(out, line{label: g.Heading.Name, kind: "group"})
			}
			for _, r := range g.Rows {
				out = append(out, line{code: r.Code, label: r.Name, amounts: r.Amounts})
			}
		}
		out = append(out, line{label: l["total"] + " " + strings.ToLower(l[string(s.Type)]), amounts: s.Totals, kind: "total"})
	}
	return out
}

func balanceSheetReport(b statements.BalanceSheet, lang string) report {
	l := labelsFor(lang)
	r := report{title: l["balanceSheet"], subtitle: l["asOf"] + " " + dayText(b.Dates[0]), lang: lang}
	for _, d := range b.Dates {
		r.columns = append(r.columns, dayText(d))
	}
	r.lines = append(r.lines, line{label: l["assets"], kind: "heading"})
	r.lines = append(r.lines, sectionLines(l, b.Assets)...)
	r.lines = append(r.lines, line{label: l["totalAssets"], amounts: b.TotalAssets, kind: "grand"})
	r.lines = append(r.lines, line{label: l["liabilities"], kind: "heading"})
	r.lines = append(r.lines, sectionLines(l, b.Liabilities)...)
	r.lines = append(r.lines, line{label: l["result"], amounts: b.Result, kind: "total"})
	// The result per year not closed yet, under the result it makes up.
	for _, y := range b.OpenYears {
		r.lines = append(r.lines, line{label: y.Label, amounts: y.Amounts})
	}
	r.lines = append(r.lines, line{label: l["totalLiabilities"], amounts: b.TotalLiabilities, kind: "grand"})
	return r
}

func profitAndLossReport(p statements.ProfitAndLoss, lang string) report {
	l := labelsFor(lang)
	r := report{title: l["profitAndLoss"], lang: lang}
	for i, x := range p.Ranges {
		if i == 0 {
			r.subtitle = l["period"] + " " + dayText(x.From) + " - " + dayText(x.To)
		}
		r.columns = append(r.columns, columnText(x, lang))
	}
	r.lines = sectionLines(l, p.Sections)
	r.lines = append(r.lines, line{label: l["grossMargin"], amounts: p.GrossMargin, kind: "total"},
		line{label: l["netResult"], amounts: p.Result, kind: "grand"})
	return r
}

func ageingReport(side appstatements.Side, a statements.Ageing, lang string) report {
	l := labelsFor(lang)
	r := report{title: l[string(side)], subtitle: l["asOf"] + " " + dayText(a.Date), lang: lang,
		columns: []string{l["b0"], l["b1"], l["b2"], l["b3"], l["total"]}}
	for _, p := range a.Parties {
		name := p.Name
		if name == "" {
			name = l["noParty"]
		}
		r.lines = append(r.lines, line{label: name, amounts: append(p.Buckets[:len(p.Buckets):len(p.Buckets)], p.Total), kind: "group"})
		for _, it := range p.Items {
			amts := make([]int64, statements.Buckets+1)
			amts[it.Bucket], amts[statements.Buckets] = it.Open, it.Open
			r.lines = append(r.lines, line{code: dayText(it.Date), label: it.Number, amounts: amts})
		}
	}
	r.lines = append(r.lines, line{label: l["total"], amounts: append(a.Totals[:len(a.Totals):len(a.Totals)], a.Total), kind: "grand"})
	return r
}

// stockValuationReport lists each SKU on hand (code, name and quantity)
// with its unit cost and value, then the total against the stock account.
func stockValuationReport(v stockbooks.Valuation, lang string) report {
	l := labelsFor(lang)
	r := report{title: l["stockValuation"], subtitle: l["asOf"] + " " + dayText(v.AsOf), lang: lang,
		columns: []string{l["unitCost"], l["value"]}}
	for _, row := range v.Rows {
		label := fmt.Sprintf("%s (%d)", row.Name, row.Quantity)
		if row.UnitCost == nil {
			r.lines = append(r.lines, line{code: row.SKUCode, label: label + " - " + l["unvalued"]})
			continue
		}
		r.lines = append(r.lines, line{code: row.SKUCode, label: label, amounts: []int64{*row.UnitCost, row.Value()}})
	}
	r.lines = append(r.lines, line{label: l["total"], amounts: []int64{0, v.Total}, kind: "grand"})
	if v.Booked != nil {
		r.lines = append(r.lines, line{label: l["booked"], amounts: []int64{0, *v.Booked}, kind: "total"},
			line{label: l["difference"], amounts: []int64{0, *v.Difference()}, kind: "total"})
	}
	return r
}

// csv writes the report as rows: code, label, then the columns' amounts
// as plain decimals.
func (r report) csv() ([]byte, error) {
	l := labelsFor(r.lang)
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write([]string{r.title, r.subtitle})
	_ = w.Write(append([]string{l["code"], l["name"]}, r.columns...))
	for _, ln := range r.lines {
		row := []string{ln.code, ln.label}
		for _, a := range ln.amounts {
			row = append(row, plain(a))
		}
		_ = w.Write(row)
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

// pdf prints the report on A4 pages.
func (r report) pdf() ([]byte, error) {
	orientation, size, width := "P", "A4", 178.0
	switch {
	case len(r.columns) > 12:
		// A year by month next to the year before: A3 across.
		orientation, size, width = "L", "A3", 388.0
	case len(r.columns) > 4:
		orientation, width = "L", 265.0
	}
	pdf := fpdf.New(orientation, "mm", size, "")
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.SetMargins(16, 16, 16)
	pdf.SetAutoPageBreak(true, 16)
	pdf.AddPage()
	pdf.SetFont("Helvetica", "B", 15)
	pdf.CellFormat(0, 8, tr(r.title), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	pdf.CellFormat(0, 6, tr(r.subtitle), "", 1, "L", false, 0, "")
	pdf.Ln(3)
	amountW := 30.0
	if len(r.columns) > 2 {
		amountW = 22
	}
	codeW := 22.0
	if len(r.columns) > 8 {
		codeW = 14
		amountW = (width - codeW - 44) / float64(len(r.columns))
	}
	labelW := width - codeW - amountW*float64(len(r.columns))
	fontSize := 8.5
	if amountW < 20 {
		fontSize = 6.5
	}
	if amountW < 15 {
		fontSize = 6
	}
	pdf.SetFont("Helvetica", "B", 8)
	pdf.CellFormat(codeW+labelW, 6, "", "B", 0, "L", false, 0, "")
	for _, c := range r.columns {
		pdf.CellFormat(amountW, 6, tr(c), "B", 0, "R", false, 0, "")
	}
	pdf.Ln(-1)
	for _, ln := range r.lines {
		style, border := "", ""
		switch ln.kind {
		case "heading":
			style = "B"
			pdf.Ln(2)
		case "group":
			style = "I"
		case "total":
			style, border = "B", "T"
		case "grand":
			style, border = "B", "TB"
		}
		pdf.SetFont("Helvetica", style, fontSize)
		pdf.CellFormat(codeW, 5.5, tr(ln.code), border, 0, "L", false, 0, "")
		pdf.CellFormat(labelW, 5.5, tr(ln.label), border, 0, "L", false, 0, "")
		for i := range r.columns {
			text := ""
			if i < len(ln.amounts) {
				text = amountText(ln.amounts[i], r.lang)
			}
			pdf.CellFormat(amountW, 5.5, text, border, 0, "R", false, 0, "")
		}
		pdf.Ln(-1)
	}
	var b bytes.Buffer
	if err := pdf.Output(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
