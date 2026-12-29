package invoices

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestPastOrderFilter_Validate(t *testing.T) {
	day := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	assert.NoError(t, PastOrderFilter{From: day, To: day}.Validate())
	assert.ErrorIs(t, PastOrderFilter{From: day, To: day.AddDate(0, 0, -1)}.Validate(), ErrPastOrdersRange)
	assert.ErrorIs(t, PastOrderFilter{To: day}.Validate(), ErrPastOrdersRange)
}
