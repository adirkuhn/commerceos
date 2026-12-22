package periods_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/periods"
)

func TestCheckNoReopened(t *testing.T) {
	assert.NoError(t, periods.CheckNoReopened(nil))

	err := periods.CheckNoReopened([]string{"2026-0007", "2026-0009"})

	assert.ErrorIs(t, err, periods.ErrHasReopenedInvoice)
	code, _, _ := errs.CodeOf(err)
	assert.Equal(t, "PERIOD_HAS_REOPENED_INVOICE", code)
	detail, ok := errs.DetailOf(err)
	assert.True(t, ok)
	assert.Equal(t, "2026-0007, 2026-0009", detail, "names the invoices to issue first")
}
