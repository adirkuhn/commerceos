package documents

import (
	"fmt"
	"strings"
	"time"
)

// Money is an amount as written in the language: "€ 1.234,56" in Dutch,
// "€1,234.56" in English.
func Money(minor int64, currency, lang string) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	return money(sign, minor/100, fmt.Sprintf("%02d", minor%100), currency, lang)
}

// MoneyE4 is Money of an amount in ten-thousandths of the currency (a
// unit price that need not be whole cents): 2 to 4 decimals, as many as
// it has.
func MoneyE4(e4 int64, currency, lang string) string {
	sign := ""
	if e4 < 0 {
		sign, e4 = "-", -e4
	}
	frac := strings.TrimRight(fmt.Sprintf("%04d", e4%10000), "0")
	for len(frac) < 2 {
		frac += "0"
	}
	return money(sign, e4/10000, frac, currency, lang)
}

func money(sign string, units int64, frac, currency, lang string) string {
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
	amount := grouped.String() + decimal + frac
	symbol := map[string]string{"EUR": "€", "USD": "$", "GBP": "£", "BRL": "R$"}[currency]
	if symbol == "" {
		return sign + currency + " " + amount
	}
	if lang == "en" {
		return sign + symbol + amount
	}
	return sign + symbol + " " + amount
}

// Date is written day-month-year in every language; "" for none.
func Date(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("02-01-2006")
}
