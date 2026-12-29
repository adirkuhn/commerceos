package invoices

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestPaymentMoveFilter_Validate(t *testing.T) {
	day := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	assert.NoError(t, PaymentMoveFilter{From: day, To: day}.Validate())
	assert.ErrorIs(t, PaymentMoveFilter{From: day, To: day.AddDate(0, 0, -1)}.Validate(), ErrPaymentMoveRange)
	assert.ErrorIs(t, PaymentMoveFilter{From: day}.Validate(), ErrPaymentMoveRange)
}
