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

// Date is written day-month-year in every language; "" for none.
func Date(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("02-01-2006")
}
