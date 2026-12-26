package oms

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ListRefundsToPayUseCase is the Refunds to pay list (#295, part 2):
// every refund the shop's customers are still owed, newest first.
type ListRefundsToPayUseCase struct {
	db   *gorm.DB
	repo omsDomain.RefundsToPayRepository
}

func NewListRefundsToPayUseCase(db *gorm.DB, repo omsDomain.RefundsToPayRepository) *ListRefundsToPayUseCase {
	return &ListRefundsToPayUseCase{db: db, repo: repo}
}

func (uc *ListRefundsToPayUseCase) Execute(ctx context.Context, f omsDomain.RefundsToPayFilter) (omsDomain.RefundsToPayPage, error) {
	f, err := f.Normalize()
	if err != nil {
		return omsDomain.RefundsToPayPage{}, fmt.Errorf("listRefundsToPay: %w", err)
	}
	var out omsDomain.RefundsToPayPage
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.repo.ListToPay(ctx, f)
		return err
	})
	if err != nil {
		return omsDomain.RefundsToPayPage{}, fmt.Errorf("listRefundsToPay: %w", err)
	}
	return out, nil
}
