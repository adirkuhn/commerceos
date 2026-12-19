//events:none a draft order is the order form being typed, saved as it goes; nothing happens to the shop until it is confirmed, and the order then raises oms.sales_order.created
package oms

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// MaxListedDrafts is how many drafts the orders list shows: drafts are
// work in progress, not an archive.
const MaxListedDrafts = 100

// OrderDraftsUseCase keeps the sales orders being written by hand (see
// omsDomain.OrderDraft). A draft is confirmed by creating the order with
// CreateSalesOrderInput.DraftID. Drafts record no events: nothing happens
// to the shop until the order exists.
type OrderDraftsUseCase struct {
	db   *gorm.DB
	repo omsDomain.OrderDraftRepository
	now  func() time.Time
}

func NewOrderDraftsUseCase(db *gorm.DB, repo omsDomain.OrderDraftRepository) *OrderDraftsUseCase {
	return &OrderDraftsUseCase{db: db, repo: repo, now: func() time.Time { return time.Now().UTC() }}
}

func (uc *OrderDraftsUseCase) Create(ctx context.Context, content json.RawMessage) (*omsDomain.OrderDraft, error) {
	d, err := omsDomain.NewOrderDraft(tenant.IDFromContext(ctx), tenant.UserIDFromContext(ctx), content, uc.now())
	if err != nil {
		return nil, fmt.Errorf("createOrderDraft: %w", err)
	}
	if err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error { return uc.repo.Create(ctx, d) }); err != nil {
		return nil, fmt.Errorf("createOrderDraft: %w", err)
	}
	return d, nil
}

func (uc *OrderDraftsUseCase) Update(ctx context.Context, id string, content json.RawMessage) (*omsDomain.OrderDraft, error) {
	var d *omsDomain.OrderDraft
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if d, err = uc.repo.FindByID(ctx, id); err != nil {
			return err
		}
		if err := d.MayChange(tenant.UserIDFromContext(ctx), tenant.OwnRecordsOnly(ctx)); err != nil {
			return err
		}
		if err := d.Revise(content, uc.now()); err != nil {
			return err
		}
		return uc.repo.Update(ctx, d)
	})
	if err != nil {
		return nil, fmt.Errorf("updateOrderDraft: %w", err)
	}
	return d, nil
}

func (uc *OrderDraftsUseCase) Get(ctx context.Context, id string) (*omsDomain.OrderDraft, error) {
	var d *omsDomain.OrderDraft
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		d, err = uc.repo.FindByID(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getOrderDraft: %w", err)
	}
	return d, nil
}

// List is the shop's drafts, the most recently changed first.
func (uc *OrderDraftsUseCase) List(ctx context.Context) ([]omsDomain.OrderDraft, error) {
	var out []omsDomain.OrderDraft
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.repo.List(ctx, MaxListedDrafts)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listOrderDrafts: %w", err)
	}
	return out, nil
}

// Delete discards a draft. A caller who may change only their own
// records (tenant.OwnRecordsOnly, #231) may discard only a draft they
// started.
func (uc *OrderDraftsUseCase) Delete(ctx context.Context, id string) error {
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if tenant.OwnRecordsOnly(ctx) {
			d, err := uc.repo.FindByID(ctx, id)
			if err != nil {
				return err
			}
			if err := d.MayChange(tenant.UserIDFromContext(ctx), true); err != nil {
				return err
			}
		}
		return uc.repo.Delete(ctx, id)
	})
	if err != nil {
		return fmt.Errorf("deleteOrderDraft: %w", err)
	}
	return nil
}
