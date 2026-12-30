package locale

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestFormatDayDate(t *testing.T) {
	tue := time.Date(2019, 2, 19, 17, 15, 0, 0, time.UTC)
	assert.Equal(t, "Tuesday 19 February", English.FormatDayDate(tue))
	assert.Equal(t, "terça-feira, 19 de fevereiro", Portuguese.FormatDayDate(tue))
	assert.Equal(t, "dinsdag 19 februari", Dutch.FormatDayDate(tue))
	assert.Equal(t, "Tuesday 19 February", Locale("").FormatDayDate(tue), "unset: English")

	sun := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	assert.Equal(t, "domingo, 1 de março", Portuguese.FormatDayDate(sun))
	assert.Equal(t, "zondag 1 maart", Dutch.FormatDayDate(sun))
}
