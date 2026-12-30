package locale

import (
	"strconv"
	"time"
)

// dayNames are each language's names of the weekdays (Sunday first) and
// months (January first).
type dayNames struct {
	weekdays [7]string
	months   [12]string
}

var namesByLocale = map[Locale]dayNames{
	English: {
		weekdays: [7]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"},
		months: [12]string{"January", "February", "March", "April", "May", "June", "July", "August",
			"September", "October", "November", "December"},
	},
	Portuguese: {
		weekdays: [7]string{"domingo", "segunda-feira", "terça-feira", "quarta-feira", "quinta-feira", "sexta-feira", "sábado"},
		months: [12]string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto",
			"setembro", "outubro", "novembro", "dezembro"},
	},
	Dutch: {
		weekdays: [7]string{"zondag", "maandag", "dinsdag", "woensdag", "donderdag", "vrijdag", "zaterdag"},
		months: [12]string{"januari", "februari", "maart", "april", "mei", "juni", "juli", "augustus",
			"september", "oktober", "november", "december"},
	},
}

// FormatDayDate writes t's day out in this language (English when unset or
// unknown), in t's own time zone: "Tuesday 19 February", "terça-feira,
// 19 de fevereiro", "dinsdag 19 februari".
func (l Locale) FormatDayDate(t time.Time) string {
	names, ok := namesByLocale[l]
	if !ok {
		l, names = English, namesByLocale[English]
	}
	day, weekday, month := strconv.Itoa(t.Day()), names.weekdays[t.Weekday()], names.months[t.Month()-1]
	if l == Portuguese {
		return weekday + ", " + day + " de " + month
	}
	return weekday + " " + day + " " + month
}
