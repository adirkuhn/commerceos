package vatreturn

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strconv"
	"time"

	"github.com/go-pdf/fpdf"

	appvat "github.com/adirkuhn/commerceos/application/vatreturn"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
)

// boxLabels name the boxes as the Dutch return does, in the export's
// language (a file is a document: it follows its own language, not the
// screen's).
var boxLabels = map[string]map[string]string{
	"nl": {
		"1a": "Leveringen/diensten belast met hoog tarief", "1b": "Leveringen/diensten belast met laag tarief",
		"1c": "Leveringen/diensten belast met overige tarieven, behalve 0%", "1d": "Privégebruik",
		"1e": "Leveringen/diensten belast met 0% of niet bij u belast",
		"2a": "Leveringen/diensten waarbij de omzetbelasting naar u is verlegd",
		"3a": "Leveringen naar landen buiten de EU (uitvoer)", "3b": "Leveringen naar of diensten in landen binnen de EU",
		"3c": "Installatie/afstandsverkopen binnen de EU", "4a": "Leveringen/diensten uit landen buiten de EU",
		"4b": "Leveringen/diensten uit landen binnen de EU", "5a": "Verschuldigde omzetbelasting", "5b": "Voorbelasting",
		"5g": "Totaal te betalen / terug te vragen",
		"title": "Btw-aangifte", "period": "Periode", "box": "Rubriek", "turnover": "Omzet", "vat": "Omzetbelasting",
		"filed": "Ingediend op", "draft": "Concept -- nog niet ingediend",
	},
	"en": {
		"1a": "Supplies/services taxed at the standard rate", "1b": "Supplies/services taxed at the reduced rate",
		"1c": "Supplies/services taxed at other rates, except 0%", "1d": "Private use",
		"1e": "Supplies/services taxed at 0% or not taxed with you",
		"2a": "Supplies/services where the VAT is reverse-charged to you",
		"3a": "Supplies to countries outside the EU (exports)", "3b": "Supplies to or services in EU countries",
		"3c": "Installation/distance sales within the EU", "4a": "Supplies/services from countries outside the EU",
		"4b": "Supplies/services from EU countries", "5a": "VAT owed", "5b": "Input VAT",
		"5g": "Total to pay / to reclaim",
		"title": "VAT return", "period": "Period", "box": "Box", "turnover": "Turnover", "vat": "VAT",
		"filed": "Filed on", "draft": "Draft -- not filed yet",
	},
	"pt-BR": {
		"1a": "Fornecimentos/serviços à alíquota padrão", "1b": "Fornecimentos/serviços à alíquota reduzida",
		"1c": "Fornecimentos/serviços a outras alíquotas, exceto 0%", "1d": "Uso privado",
		"1e": "Fornecimentos/serviços a 0% ou não tributados por você",
		"2a": "Fornecimentos/serviços com IVA revertido para você",
		"3a": "Fornecimentos para países fora da UE (exportação)", "3b": "Fornecimentos ou serviços para países da UE",
		"3c": "Instalação/vendas à distância na UE", "4a": "Fornecimentos/serviços de países fora da UE",
		"4b": "Fornecimentos/serviços de países da UE", "5a": "IVA devido", "5b": "IVA dedutível",
		"5g": "Total a pagar / a receber",
		"title": "Declaração de IVA", "period": "Período", "box": "Quadro", "turnover": "Faturamento", "vat": "IVA",
		"filed": "Enviada em", "draft": "Rascunho -- ainda não enviada",
	},
}

func labels(lang string) map[string]string {
	if l, ok := boxLabels[lang]; ok {
		return l
	}
	return boxLabels["nl"]
}

func period(d appvat.Detail) string {
	return d.Period.Start.Format("02-01-2006") + " - " + d.Period.End.Format("02-01-2006")
}

// returnCSV is the return one row per box, then 5a, 5b and 5g.
func returnCSV(d appvat.Detail, lang string) ([]byte, error) {
	l := labels(lang)
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write([]string{l["box"], "", l["turnover"], l["vat"]})
	for _, box := range vatreturn.Boxes {
		a := d.Boxes[box]
		row := []string{string(box), l[string(box)], "", ""}
		if box.HasTurnover() {
			row[2] = strconv.FormatInt(a.Turnover, 10)
		}
		if box.HasVAT() {
			row[3] = strconv.FormatInt(a.VAT, 10)
		}
		_ = w.Write(row)
	}
	_ = w.Write([]string{"5a", l["5a"], "", strconv.FormatInt(d.Boxes.Owed(), 10)})
	_ = w.Write([]string{"5g", l["5g"], "", strconv.FormatInt(d.Boxes.Payable(), 10)})
	w.Flush()
	return b.Bytes(), w.Error()
}

// returnPDF prints the return as a page to type in at the tax office.
func returnPDF(d appvat.Detail, lang string) ([]byte, error) {
	l := labels(lang)
	pdf := fpdf.New("P", "mm", "A4", "")
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.SetMargins(18, 18, 18)
	pdf.AddPage()
	pdf.SetFont("Helvetica", "B", 16)
	pdf.CellFormat(0, 9, tr(l["title"]), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 10)
	pdf.CellFormat(0, 6, tr(l["period"]+": "+period(d)), "", 1, "L", false, 0, "")
	status := l["draft"]
	if d.Period.Filed != nil {
		status = l["filed"] + ": " + d.Period.Filed.FiledAt.In(time.UTC).Format("02-01-2006")
	}
	pdf.CellFormat(0, 6, tr(status), "", 1, "L", false, 0, "")
	pdf.Ln(4)
	pdf.SetFont("Helvetica", "B", 9)
	pdf.CellFormat(14, 7, tr(l["box"]), "B", 0, "L", false, 0, "")
	pdf.CellFormat(110, 7, "", "B", 0, "L", false, 0, "")
	pdf.CellFormat(25, 7, tr(l["turnover"]), "B", 0, "R", false, 0, "")
	pdf.CellFormat(25, 7, tr(l["vat"]), "B", 1, "R", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	row := func(box, label, turnover, vat string) {
		pdf.CellFormat(14, 6.5, box, "", 0, "L", false, 0, "")
		pdf.CellFormat(110, 6.5, tr(label), "", 0, "L", false, 0, "")
		pdf.CellFormat(25, 6.5, turnover, "", 0, "R", false, 0, "")
		pdf.CellFormat(25, 6.5, vat, "", 1, "R", false, 0, "")
	}
	euros := func(n int64) string { return fmt.Sprintf("%d", n) }
	for _, box := range vatreturn.Boxes {
		a := d.Boxes[box]
		t, v := "", ""
		if box.HasTurnover() {
			t = euros(a.Turnover)
		}
		if box.HasVAT() {
			v = euros(a.VAT)
		}
		if box == vatreturn.Box5b {
			row("5a", l["5a"], "", euros(d.Boxes.Owed()))
		}
		row(string(box), l[string(box)], t, v)
	}
	pdf.SetFont("Helvetica", "B", 9)
	row("5g", l["5g"], "", euros(d.Boxes.Payable()))
	var b bytes.Buffer
	if err := pdf.Output(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// icpCSV lists the EU customers as the ICP form asks: country, VAT
// number, goods and services in whole euros.
func icpCSV(l appvat.ICPListing) ([]byte, error) {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"country", "vat_number", "goods", "services"})
	for _, x := range l.Lines {
		_ = w.Write([]string{x.Country, x.VATNumber, strconv.FormatInt(x.Goods, 10), strconv.FormatInt(x.Services, 10)})
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

func cents(n int64) string {
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	return fmt.Sprintf("%s%d.%02d", sign, n/100, n%100)
}

func rate(bp int) string { return strconv.FormatFloat(float64(bp)/100, 'f', -1, 64) }

// ossCSV lists a quarter's OSS return per country and rate, in euros and
// cents.
func ossCSV(q appvat.OSSQuarter) ([]byte, error) {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"country", "rate_percent", "taxable_amount", "vat_amount"})
	for _, x := range q.Lines {
		_ = w.Write([]string{x.Country, rate(x.RateBasisPoints), cents(x.BaseMinor), cents(x.VATMinor)})
	}
	w.Flush()
	return b.Bytes(), w.Error()
}
