package channels

import (
	"context"
	"fmt"

	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
)

// BolPushRefusedNotice is one channels.bol_offer.push_refused event, as
// the shop is told about it.
type BolPushRefusedNotice struct {
	ProductID   string
	ProductName string
	// OfferEAN is the EAN the linked offer was made for; EAN the product's
	// EAN now.
	OfferEAN string
	EAN      string
	Reason   string
	// StockNotZeroed: setting the old offer's stock to 0 failed (it is
	// retried), so the old offer is still on sale with its old stock.
	StockNotZeroed bool
}

// NotifyBolPushRefusedUseCase tells the shop (bell, and email when its
// notification settings send Bol offer notices by email) that a product's
// push to its Bol offer was refused, and whether the old offer was set to
// 0 or is still on sale on Bol. The notice links to the product's Bol tab,
// where the offer is fixed.
type NotifyBolPushRefusedUseCase struct {
	notifier notifier
}

func NewNotifyBolPushRefusedUseCase(notifier notifier) *NotifyBolPushRefusedUseCase {
	return &NotifyBolPushRefusedUseCase{notifier: notifier}
}

func (uc *NotifyBolPushRefusedUseCase) Execute(ctx context.Context, n BolPushRefusedNotice) error {
	typ := notificationsDomain.TypeBolPushRefused
	if n.StockNotZeroed {
		typ = notificationsDomain.TypeBolPushRefusedStockKept
	}
	_, err := uc.notifier.Execute(ctx, appnotifications.CreateNotificationInput{
		Type:   typ,
		Params: map[string]any{"product": n.ProductName, "reason": n.Reason, "offer_ean": n.OfferEAN, "ean": n.EAN},
		Link:   "/products/" + n.ProductID + "?tab=bol",
	})
	if err != nil {
		return fmt.Errorf("notifyBolPushRefused: %w", err)
	}
	return nil
}
