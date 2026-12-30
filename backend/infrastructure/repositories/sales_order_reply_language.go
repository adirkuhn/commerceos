package repositories

import (
	"context"
	"fmt"

	"gorm.io/gorm"
)

// OrderLanguage is the language of order id; "" unknown, or no such order.
func (r *SalesOrderRepo) OrderLanguage(ctx context.Context, id string) (string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", err
	}
	var langs []string
	if err := tx.Raw(`SELECT language FROM sales_orders WHERE id = ?`, id).Scan(&langs).Error; err != nil {
		return "", fmt.Errorf("salesOrderRepo.OrderLanguage: %w", err)
	}
	if len(langs) == 0 {
		return "", nil
	}
	return langs[0], nil
}

// LatestOrderLanguage is the language of customerID's latest order that
// has one (by when it was placed); "" when none has.
func (r *SalesOrderRepo) LatestOrderLanguage(ctx context.Context, customerID string) (string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", err
	}
	var langs []string
	if err := tx.Raw(`SELECT language FROM sales_orders WHERE customer_id = ? AND language <> ''
		ORDER BY occurred_at DESC, created_at DESC LIMIT 1`, customerID).Scan(&langs).Error; err != nil {
		return "", fmt.Errorf("salesOrderRepo.LatestOrderLanguage: %w", err)
	}
	if len(langs) == 0 {
		return "", nil
	}
	return langs[0], nil
}

// ReplyLanguages are the orders' and the shop's languages the replies about
// a customer's WhatsApp number, and their email change emails, go in
// (#386); each read in the caller's tenant transaction.
type ReplyLanguages struct {
	*SalesOrderRepo
	settings *TenantSettingsRepo
}

func NewReplyLanguages(db *gorm.DB) ReplyLanguages {
	return ReplyLanguages{SalesOrderRepo: NewSalesOrderRepo(db), settings: NewTenantSettingsRepo(db)}
}

// ShopLanguage is the shop's language; "" never set.
func (r ReplyLanguages) ShopLanguage(ctx context.Context) (string, error) {
	s, err := r.settings.Get(ctx)
	if err != nil {
		return "", fmt.Errorf("replyLanguages.ShopLanguage: %w", err)
	}
	return string(s.Language), nil
}
