package docpdf

import (
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/documents"
)

// labels are the printed words, per document language (not the screen's).
type labels struct {
	order, shipping                                                  string
	invoice, creditNote, quote, draft                                string
	number, date, dueDate, validUntil, reference, credits, vatNumber string
	description, quantity, unitPrice, vat, amount                    string
	subtotal, vatOn, total, pricesInclVAT, kor                       string
	payBefore, payNoDate, coc, iban, bic, page, quoteValid, file     string
	invoiceDate, quoteDate, orderDate, scanToPay                     string
}

var byLanguage = map[string]labels{
	"en": {
		invoice: "Invoice", creditNote: "Credit note", quote: "Quote", order: "Order confirmation", shipping: "Shipping", draft: "DRAFT",
		number: "Number", date: "Date", dueDate: "Due date", validUntil: "Valid until", reference: "Your reference", credits: "Credits invoice", vatNumber: "VAT no.",
		description: "Description", quantity: "Qty", unitPrice: "Price", vat: "VAT", amount: "Amount",
		subtotal: "Subtotal", vatOn: "VAT %s on %s", total: "Total", pricesInclVAT: "Prices include VAT.",
		kor:       "No VAT charged: small business scheme (KOR).",
		payBefore: "Please pay %s by %s to %s, mentioning %s.", payNoDate: "Please pay %s to %s, mentioning %s.",
		coc: "CoC", iban: "IBAN", bic: "BIC", page: "Page %d of %d", quoteValid: "This quote is valid until %s.", file: "invoice",
		invoiceDate: "Invoice date", quoteDate: "Quote date", orderDate: "Order date", scanToPay: "Scan to pay",
	},
	"nl": {
		invoice: "Factuur", creditNote: "Creditfactuur", quote: "Offerte", order: "Orderbevestiging", shipping: "Verzending", draft: "CONCEPT",
		number: "Nummer", date: "Datum", dueDate: "Vervaldatum", validUntil: "Geldig tot", reference: "Uw referentie", credits: "Crediteert factuur", vatNumber: "Btw-nr.",
		description: "Omschrijving", quantity: "Aantal", unitPrice: "Prijs", vat: "Btw", amount: "Bedrag",
		subtotal: "Subtotaal", vatOn: "Btw %s over %s", total: "Totaal", pricesInclVAT: "Prijzen zijn inclusief btw.",
		kor:       "Geen btw berekend: kleineondernemersregeling (KOR).",
		payBefore: "Graag %s betalen voor %s op %s, onder vermelding van %s.", payNoDate: "Graag %s betalen op %s, onder vermelding van %s.",
		coc: "KvK", iban: "IBAN", bic: "BIC", page: "Pagina %d van %d", quoteValid: "Deze offerte is geldig tot %s.", file: "factuur",
		invoiceDate: "Factuurdatum", quoteDate: "Offertedatum", orderDate: "Orderdatum", scanToPay: "Scan om te betalen",
	},
	"pt-BR": {
		invoice: "Fatura", creditNote: "Nota de crédito", quote: "Orçamento", order: "Confirmação de pedido", shipping: "Frete", draft: "RASCUNHO",
		number: "Número", date: "Data", dueDate: "Vencimento", validUntil: "Válido até", reference: "Sua referência", credits: "Credita a fatura", vatNumber: "Nº IVA",
		description: "Descrição", quantity: "Qtd", unitPrice: "Preço", vat: "IVA", amount: "Valor",
		subtotal: "Subtotal", vatOn: "IVA %s sobre %s", total: "Total", pricesInclVAT: "Os preços incluem IVA.",
		kor:       "Sem IVA: regime de pequenas empresas (KOR).",
		payBefore: "Por favor, pague %s até %s para %s, mencionando %s.", payNoDate: "Por favor, pague %s para %s, mencionando %s.",
		coc: "CCI", iban: "IBAN", bic: "BIC", page: "Página %d de %d", quoteValid: "Este orçamento é válido até %s.", file: "fatura",
		invoiceDate: "Data da fatura", quoteDate: "Data do orçamento", orderDate: "Data do pedido", scanToPay: "Escaneie para pagar",
	},
}

func labelsFor(lang string) labels {
	if l, ok := byLanguage[lang]; ok {
		return l
	}
	return byLanguage["en"]
}

func (l labels) title(k documents.Kind) string {
	switch k {
	case documents.KindCreditNote:
		return l.creditNote
	case documents.KindQuote:
		return l.quote
	case documents.KindOrder:
		return l.order
	}
	return l.invoice
}

// dateOf names the document's date in its facts row.
func (l labels) dateOf(k documents.Kind) string {
	switch k {
	case documents.KindInvoice:
		return l.invoiceDate
	case documents.KindQuote:
		return l.quoteDate
	case documents.KindOrder:
		return l.orderDate
	}
	return l.date
}

// Filename is what the PDF is saved as: "factuur-2026-0001.pdf".
func Filename(d documents.Document) string {
	l := labelsFor(d.Language)
	name := strings.ToLower(strings.ReplaceAll(l.title(d.Kind), " ", "-"))
	name = strings.NewReplacer("ç", "c", "é", "e", "ã", "a").Replace(name)
	number := d.Number
	if number == "" {
		number = strings.ToLower(l.draft)
	}
	return fmt.Sprintf("%s-%s.pdf", name, number)
}

// money is an amount as written in the language: "€ 1.234,56" in Dutch,
// "€1,234.56" in English.
func money(minor int64, currency, lang string) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	units, cents := minor/100, minor%100
	thousands, decimal := ",", "."
	if lang != "en" {
		thousands, decimal = ".", ","
	}
	digits := fmt.Sprintf("%d", units)
	var grouped strings.Builder
	for i, c := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			grouped.WriteString(thousands)
		}
		grouped.WriteRune(c)
	}
	amount := fmt.Sprintf("%s%s%02d", grouped.String(), decimal, cents)
	symbol := map[string]string{"EUR": "€", "USD": "$", "GBP": "£", "BRL": "R$"}[currency]
	if symbol == "" {
		return sign + currency + " " + amount
	}
	if lang == "en" {
		return sign + symbol + amount
	}
	return sign + symbol + " " + amount
}

// quantity drops trailing zeros: 1500 thousandths is "1,5" in Dutch.
func quantity(milli int64, lang string) string {
	sign := ""
	if milli < 0 {
		sign, milli = "-", -milli
	}
	s := fmt.Sprintf("%d", milli/1000)
	if frac := milli % 1000; frac != 0 {
		dec := "."
		if lang != "en" {
			dec = ","
		}
		s += dec + strings.TrimRight(fmt.Sprintf("%03d", frac), "0")
	}
	return sign + s
}

// rate is a VAT rate: 2100 basis points is "21%", 550 is "5,5%".
func rate(bp int, lang string) string {
	return quantity(int64(bp)*10, lang) + "%"
}

// date is written day-month-year in every language.
func date(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("02-01-2006")
}
