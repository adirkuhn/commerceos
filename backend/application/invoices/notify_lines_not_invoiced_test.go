package invoices_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
)

type stubNotifier struct {
	got []appnotifications.CreateNotificationInput
	err error
}

func (s *stubNotifier) Execute(_ context.Context, in appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error) {
	s.got = append(s.got, in)
	return &notificationsDomain.Notification{}, s.err
}

// #337: the shop is told which items added after the invoice was issued
// are on no document, with a link to the order.
func TestNotifyLinesNotInvoiced(t *testing.T) {
	n := &stubNotifier{}
	uc := appinvoices.NewNotifyLinesNotInvoicedUseCase(n)

	require.NoError(t, uc.Execute(context.Background(), appinvoices.LinesNotInvoiced{
		SalesOrderID: "order-1", OrderNumber: "1042", Items: []string{"Product C", "Product D"},
	}))

	require.Len(t, n.got, 1)
	assert.Equal(t, notificationsDomain.TypeOrderLinesNotInvoiced, n.got[0].Type)
	assert.Equal(t, "/sales-orders/order-1", n.got[0].Link)
	assert.Equal(t, map[string]any{"order": "1042", "items": "Product C, Product D"}, n.got[0].Params)
}

func TestNotifyLinesNotInvoiced_failureIsReported(t *testing.T) {
	uc := appinvoices.NewNotifyLinesNotInvoicedUseCase(&stubNotifier{err: errors.New("db down")})

	assert.ErrorContains(t, uc.Execute(context.Background(), appinvoices.LinesNotInvoiced{SalesOrderID: "order-1"}), "db down")
}
