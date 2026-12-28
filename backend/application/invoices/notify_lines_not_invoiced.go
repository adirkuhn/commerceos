package invoices

import (
	"context"
	"fmt"
	"strings"

	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
)

// LinesNotInvoiced is one invoices.invoice.lines_not_invoiced event, as the
// shop is told about it.
type LinesNotInvoiced struct {
	SalesOrderID string
	OrderNumber  string
	// Items are the names of the items on no document.
	Items []string
}

type notifier interface {
	Execute(ctx context.Context, in appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error)
}

// NotifyLinesNotInvoicedUseCase tells the shop (bell, and email when its
// settings send these by email) that items added to an order after its
// invoice was issued are on no invoice or credit note (#337), linking the
// order.
type NotifyLinesNotInvoicedUseCase struct {
	notifier notifier
}

func NewNotifyLinesNotInvoicedUseCase(n notifier) *NotifyLinesNotInvoicedUseCase {
	return &NotifyLinesNotInvoicedUseCase{notifier: n}
}

func (uc *NotifyLinesNotInvoicedUseCase) Execute(ctx context.Context, l LinesNotInvoiced) error {
	_, err := uc.notifier.Execute(ctx, appnotifications.CreateNotificationInput{
		Type:   notificationsDomain.TypeOrderLinesNotInvoiced,
		Params: map[string]any{"order": l.OrderNumber, "items": strings.Join(l.Items, ", ")},
		Link:   "/sales-orders/" + l.SalesOrderID,
	})
	if err != nil {
		return fmt.Errorf("notifyLinesNotInvoiced: %w", err)
	}
	return nil
}
