package periods

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// ErrHasReopenedInvoice: an invoice reopened from issued (a draft that
// keeps its number, #281) is dated in the period. Filing its VAT return or
// closing its year would lock it out of the books for good, so it is
// issued again first. The numbers follow as the error's detail.
var ErrHasReopenedInvoice = errs.NewWithCause("PERIOD_HAS_REOPENED_INVOICE",
	"invoices reopened to be fixed are dated in this period; issue them again first")

// ReopenedInvoices finds the reopened invoices (drafts that keep their
// number) dated from from through to: their numbers, in order.
type ReopenedInvoices interface {
	KeptNumbersBetween(ctx context.Context, from, to time.Time) ([]string, error)
}

// CheckNoReopened refuses a period holding the reopened invoices numbers.
func CheckNoReopened(numbers []string) error {
	if len(numbers) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrHasReopenedInvoice, strings.Join(numbers, ", "))
}
