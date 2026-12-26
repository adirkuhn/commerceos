package oms

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WooRefundMethodsUseCase reads and sets, per WooCommerce payment method,
// how the shop's refunds of orders paid with it are paid back: through the
// gateway, recorded in WooCommerce only, or by hand (the default).
type WooRefundMethodsUseCase struct {
	db     *gorm.DB
	repo   omsDomain.WooRefundMethodRepository
	outbox eventrecord.Enqueuer
}

func NewWooRefundMethodsUseCase(db *gorm.DB, repo omsDomain.WooRefundMethodRepository, outbox eventrecord.Enqueuer) *WooRefundMethodsUseCase {
	return &WooRefundMethodsUseCase{db: db, repo: repo, outbox: outbox}
}

// WooRefundMethodInput is one method as staff set it, whole.
type WooRefundMethodInput struct {
	PaymentMethod     string
	Mode              string
	MaxOrderAgeDays   *int
	RecheckAfterHours int
}

// List is every method the shop saved or its WooCommerce orders carry.
func (uc *WooRefundMethodsUseCase) List(ctx context.Context) ([]omsDomain.WooRefundMethodEntry, error) {
	var out []omsDomain.WooRefundMethodEntry
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.list(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listWooRefundMethods: %w", err)
	}
	return out, nil
}

// Update sets the methods given, leaving the others as they are, and
// raises oms.woocommerce_refund_method.updated for each that changed.
// Refunds recorded afterwards start by it; pending ones are checked
// against it again before they are sent.
func (uc *WooRefundMethodsUseCase) Update(ctx context.Context, in []WooRefundMethodInput) ([]omsDomain.WooRefundMethodEntry, error) {
	if len(in) == 0 {
		return nil, fmt.Errorf("updateWooRefundMethods: %w", omsDomain.ErrWooRefundMethodsEmpty)
	}
	next := make([]omsDomain.WooRefundMethod, 0, len(in))
	seen := map[string]bool{}
	for _, i := range in {
		m, err := omsDomain.NewWooRefundMethod(i.PaymentMethod, omsDomain.WooRefundMode(i.Mode), i.MaxOrderAgeDays, i.RecheckAfterHours)
		if err != nil {
			return nil, fmt.Errorf("updateWooRefundMethods: %w", err)
		}
		if seen[m.PaymentMethod] {
			return nil, fmt.Errorf("updateWooRefundMethods: %w", omsDomain.ErrWooRefundMethodGivenTwice)
		}
		seen[m.PaymentMethod] = true
		next = append(next, m)
	}
	var out []omsDomain.WooRefundMethodEntry
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		saved, err := uc.repo.List(ctx)
		if err != nil {
			return err
		}
		before := omsDomain.WooRefundMethods{}
		for _, m := range saved {
			before[m.PaymentMethod] = m
		}
		var changed []omsDomain.WooRefundMethod
		for _, m := range next {
			if _, ok := before[m.PaymentMethod]; ok && before.For(m.PaymentMethod).Equal(m) {
				continue
			}
			changed = append(changed, m)
		}
		if len(changed) > 0 {
			if err := uc.repo.Save(ctx, changed); err != nil {
				return err
			}
		}
		for _, m := range changed {
			was := before.For(m.PaymentMethod)
			if err := eventrecord.Record(ctx, uc.outbox, events.WooCommerceRefundMethodUpdated, tenant.IDFromContext(ctx),
				eventrecord.Data{"payment_method": m.PaymentMethod}, eventrecord.NewChanges().
					Set("mode", string(was.Mode), string(m.Mode)).
					Set("max_order_age_days", was.MaxOrderAgeDays, m.MaxOrderAgeDays).
					Set("recheck_after_hours", was.RecheckAfterHours, m.RecheckAfterHours)); err != nil {
				return err
			}
		}
		out, err = uc.list(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("updateWooRefundMethods: %w", err)
	}
	return out, nil
}

func (uc *WooRefundMethodsUseCase) list(ctx context.Context) ([]omsDomain.WooRefundMethodEntry, error) {
	saved, err := uc.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	seen, err := uc.repo.Seen(ctx)
	if err != nil {
		return nil, err
	}
	return omsDomain.WooRefundMethodList(saved, seen), nil
}
