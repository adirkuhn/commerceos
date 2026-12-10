package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
)

type deliveryAssignmentModel struct {
	TenantID            string    `gorm:"primaryKey;type:uuid"`
	SalesOrderID        string    `gorm:"primaryKey;type:uuid"`
	CourierID           string    `gorm:"type:uuid"`
	DeliveryDate        time.Time `gorm:"type:date"`
	DistanceMeters      *int
	OrderNumber         string
	ShippingMethod      string
	ShippingMethodTitle string
	RecipientName       string
	RecipientCity       string
	AssignedAt          time.Time
	UpdatedAt           time.Time
}

func (deliveryAssignmentModel) TableName() string { return "delivery_assignments" }

// DeliveryAssignmentRepo stores which courier delivers which order.
type DeliveryAssignmentRepo struct{ db *gorm.DB }

var _ deliveriesDomain.AssignmentRepository = (*DeliveryAssignmentRepo)(nil)

func NewDeliveryAssignmentRepo(db *gorm.DB) *DeliveryAssignmentRepo {
	return &DeliveryAssignmentRepo{db: db}
}

func (r *DeliveryAssignmentRepo) Get(ctx context.Context, salesOrderID string) (*deliveriesDomain.Assignment, error) {
	tx, err := deliveriesTx(ctx, "deliveryAssignmentRepo")
	if err != nil {
		return nil, err
	}
	var m deliveryAssignmentModel
	err = tx.Where("sales_order_id = ?", salesOrderID).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, deliveriesDomain.ErrAssignmentNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("deliveryAssignmentRepo.Get: %w", err)
	}
	a := m.toDomain()
	return &a, nil
}

func (r *DeliveryAssignmentRepo) Upsert(ctx context.Context, a *deliveriesDomain.Assignment) error {
	tx, err := deliveriesTx(ctx, "deliveryAssignmentRepo")
	if err != nil {
		return err
	}
	m := deliveryAssignmentModel(*a)
	err = tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "sales_order_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"courier_id", "delivery_date", "distance_meters", "order_number", "shipping_method",
			"shipping_method_title", "recipient_name", "recipient_city", "assigned_at", "updated_at",
		}),
	}).Create(&m).Error
	if err != nil {
		return fmt.Errorf("deliveryAssignmentRepo.Upsert: %w", err)
	}
	return nil
}

func (r *DeliveryAssignmentRepo) Delete(ctx context.Context, salesOrderID string) error {
	tx, err := deliveriesTx(ctx, "deliveryAssignmentRepo")
	if err != nil {
		return err
	}
	res := tx.Where("sales_order_id = ?", salesOrderID).Delete(&deliveryAssignmentModel{})
	if res.Error != nil {
		return fmt.Errorf("deliveryAssignmentRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return deliveriesDomain.ErrAssignmentNotFound
	}
	return nil
}

func (r *DeliveryAssignmentRepo) ListForCourier(ctx context.Context, courierID string, from, to time.Time) ([]deliveriesDomain.Assignment, error) {
	tx, err := deliveriesTx(ctx, "deliveryAssignmentRepo")
	if err != nil {
		return nil, err
	}
	var ms []deliveryAssignmentModel
	err = tx.Where("courier_id = ? AND delivery_date >= ?::date AND delivery_date <= ?::date",
		courierID, from.Format(time.DateOnly), to.Format(time.DateOnly)).
		Order("delivery_date, order_number").Find(&ms).Error
	if err != nil {
		return nil, fmt.Errorf("deliveryAssignmentRepo.ListForCourier: %w", err)
	}
	return assignmentsToDomain(ms), nil
}

func (r *DeliveryAssignmentRepo) ListForOrders(ctx context.Context, salesOrderIDs []string) ([]deliveriesDomain.Assignment, error) {
	if len(salesOrderIDs) == 0 {
		return []deliveriesDomain.Assignment{}, nil
	}
	tx, err := deliveriesTx(ctx, "deliveryAssignmentRepo")
	if err != nil {
		return nil, err
	}
	var ms []deliveryAssignmentModel
	if err := tx.Where("sales_order_id IN ?", salesOrderIDs).Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("deliveryAssignmentRepo.ListForOrders: %w", err)
	}
	return assignmentsToDomain(ms), nil
}

func (r *DeliveryAssignmentRepo) CountForCourier(ctx context.Context, courierID string) (int64, error) {
	tx, err := deliveriesTx(ctx, "deliveryAssignmentRepo")
	if err != nil {
		return 0, err
	}
	var n int64
	if err := tx.Model(&deliveryAssignmentModel{}).Where("courier_id = ?", courierID).Count(&n).Error; err != nil {
		return 0, fmt.Errorf("deliveryAssignmentRepo.CountForCourier: %w", err)
	}
	return n, nil
}

func (m deliveryAssignmentModel) toDomain() deliveriesDomain.Assignment {
	a := deliveriesDomain.Assignment(m)
	a.DeliveryDate = calendarDay(m.DeliveryDate)
	return a
}

func assignmentsToDomain(ms []deliveryAssignmentModel) []deliveriesDomain.Assignment {
	out := make([]deliveriesDomain.Assignment, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.toDomain())
	}
	return out
}
