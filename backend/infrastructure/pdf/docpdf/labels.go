package docpdf

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/documents"
)

// labels are the printed words, per document language (not the screen's).
type labels struct {
	order, shipping, fee, discountIncl                               string
	invoice, creditNote, quote, draft                                string
	number, date, dueDate, validUntil, reference, credits, vatNumber string
	description, quantity, unitPrice, vat, amount                    string
	subtotal, vatOn, total, pricesInclVAT, kor                       string
	coc, iban, bic, page, quoteValid                                 string
	invoiceDate, quoteDate, orderDate, scanToPay                     string
}

var byLanguage = map[string]labels{
	"en": {
		invoice: "Invoice", creditNote: "Credit note", quote: "Quote", order: "Order confirmation", shipping: "Shipping", fee: "Fee", discountIncl: "incl. %s discount", draft: "DRAFT",
		number: "Number", date: "Date", dueDate: "Due date", validUntil: "Valid until", reference: "Your reference", credits: "Credits invoice", vatNumber: "VAT no.",
		description: "Description", quantity: "Qty", unitPrice: "Price", vat: "VAT", amount: "Amount",
		subtotal: "Subtotal", vatOn: "VAT %s on %s", total: "Total", pricesInclVAT: "Prices include VAT.",
		kor: "No VAT charged: small business scheme (KOR).",
		coc: "CoC", iban: "IBAN", bic: "BIC", page: "Page %d of %d", quoteValid: "This quote is valid until %s.",
		invoiceDate: "Invoice date", quoteDate: "Quote date", orderDate: "Order date", scanToPay: "Scan to pay",
	},
	"nl": {
		invoice: "Factuur", creditNote: "Creditfactuur", quote: "Offerte", order: "Orderbevestiging", shipping: "Verzending", fee: "Toeslag", discountIncl: "incl. %s korting", draft: "CONCEPT",
		number: "Nummer", date: "Datum", dueDate: "Vervaldatum", validUntil: "Geldig tot", reference: "Uw referentie", credits: "Crediteert factuur", vatNumber: "Btw-nr.",
		description: "Omschrijving", quantity: "Aantal", unitPrice: "Prijs", vat: "Btw", amount: "Bedrag",
		subtotal: "Subtotaal", vatOn: "Btw %s over %s", total: "Totaal", pricesInclVAT: "Prijzen zijn inclusief btw.",
		kor: "Geen btw berekend: kleineondernemersregeling (KOR).",
		coc: "KvK", iban: "IBAN", bic: "BIC", page: "Pagina %d van %d", quoteValid: "Deze offerte is geldig tot %s.",
		invoiceDate: "Factuurdatum", quoteDate: "Offertedatum", orderDate: "Orderdatum", scanToPay: "Scan om te betalen",
	},
	"pt-BR": {
		invoice: "Fatura", creditNote: "Nota de crédito", quote: "Orçamento", order: "Confirmação de pedido", shipping: "Frete", fee: "Taxa", discountIncl: "incl. %s de desconto", draft: "RASCUNHO",
		number: "Número", date: "Data", dueDate: "Vencimento", validUntil: "Válido até", reference: "Sua referência", credits: "Credita a fatura", vatNumber: "Nº IVA",
		description: "Descrição", quantity: "Qtd", unitPrice: "Preço", vat: "IVA", amount: "Valor",
		subtotal: "Subtotal", vatOn: "IVA %s sobre %s", total: "Total", pricesInclVAT: "Os preços incluem IVA.",
		kor: "Sem IVA: regime de pequenas empresas (KOR).",
		coc: "CCI", iban: "IBAN", bic: "BIC", page: "Página %d de %d", quoteValid: "Este orçamento é válido até %s.",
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

// maxStem is the most characters a file name has before its extension.
const maxStem = 100

// Filename is what the PDF is saved, attached and opened as:
// "Acme BV - 2026-3153.pdf" (FilenameAs).
func Filename(d documents.Document) string { return FilenameAs(d, ".pdf") }

// FilenameAs is the name every file of the document is saved under, ext
// (".pdf", ".xml") after it: "<recipient> - <number>", the recipient being
// the name it is addressed to (the company, else the person). A draft has
// the word for draft, in the document's language, for its number; without
// a recipient the name is the number alone, or for a draft the document's
// title ("Offerte - concept"). Characters no file system or header takes
// (/ \ : * ? " < > |, control characters) are left out, and the name is
// cut to maxStem characters, from the recipient, so the number stays.
func FilenameAs(d documents.Document, ext string) string {
	l := labelsFor(d.Language)
	number := fileSafe(d.Number, "-")
	if number == "" {
		number = strings.ToLower(l.draft)
	}
	to := fileSafe(d.Recipient.Name, "")
	if to == "" && d.Number == "" {
		to = l.title(d.Kind)
	}
	if to == "" {
		return number + ext
	}
	room := maxStem - utf8.RuneCountInString(number) - len(" - ")
	if r := []rune(to); len(r) > room {
		to = trimName(string(r[:max(room, 1)]))
	}
	return to + " - " + number + ext
}

// fileSafe is s with what a file name cannot hold replaced by with,
// runs of white space as one space, and no spaces or dots at either end
// (Windows drops trailing ones, a leading dot hides the file).
func fileSafe(s, with string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case strings.ContainsRune(`/\:*?"<>|`, r):
			b.WriteString(with)
			continue
		case unicode.IsSpace(r):
			space = true
			continue
		case unicode.IsControl(r) || r == utf8.RuneError || (unicode.Is(unicode.Cf, r) && r != zwj):
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	return trimName(b.String())
}

// zwj joins emoji into one ("👩‍🍳"); other format characters (a right-to-left
// override can disguise an extension) are left out.
const zwj = 0x200D

func trimName(s string) string { return strings.Trim(s, " .") }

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
