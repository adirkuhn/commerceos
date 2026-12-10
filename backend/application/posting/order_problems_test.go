package posting_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/posting"
)

// orderCodes stands in for application/tax.FillOrderVATCodes.
type orderCodes struct {
	left  int
	calls []string
}

func (o *orderCodes) FillMissing(_ context.Context, orderID string) (int, error) {
	o.calls = append(o.calls, orderID)
	return o.left, nil
}

func TestOrderProblems_recordsASalesOrderProblemAndRaisesTheEvent(t *testing.T) {
	f := setUp(t)
	outbox := &eventrecordtest.Outbox{}
	r := postingapp.NewOrderProblems(f.index, outbox, func() time.Time { return now })

	require.NoError(t, r.Record(shopCtx(), "order-1", "VAT_CODE_NONE_FOR_SALES_LINE"))

	list, err := f.svc.Problems(shopCtx())
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, posting.SalesOrder, list[0].SourceType)
	assert.Equal(t, "order-1", list[0].SourceID)
	assert.Equal(t, "VAT_CODE_NONE_FOR_SALES_LINE", list[0].Code)
	assert.Contains(t, outbox.Subjects(), "bookkeeping.posting.failed")
}

func TestRetry_aSalesOrderProblemFillsItsLinesCodes(t *testing.T) {
	f := setUp(t)
	codes := &orderCodes{left: 1}
	f.svc.WithOrderVATCodes(codes)
	r := postingapp.NewOrderProblems(f.index, f.outbox, func() time.Time { return now })
	require.NoError(t, r.Record(shopCtx(), "order-1", "VAT_CODE_NONE_FOR_SALES_LINE"))
	list, err := f.svc.Problems(shopCtx())
	require.NoError(t, err)

	after, err := f.svc.Retry(shopCtx(), list[0].ID)
	require.NoError(t, err)
	require.NotNil(t, after, "a line still lacks a code")
	assert.Equal(t, 2, after.Attempts)

	codes.left = 0
	after, err = f.svc.Retry(shopCtx(), list[0].ID)
	require.NoError(t, err)
	assert.Nil(t, after, "every line coded: the problem is gone")
	assert.Equal(t, []string{"order-1", "order-1"}, codes.calls)
	assert.Empty(t, f.books.entries, "an order posts nothing")
}
