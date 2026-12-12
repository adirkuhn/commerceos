package shipping

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ListHandoversUseCase lists the handovers made since a moment (the start
// of today, for "Handed over today"), for one handler or all.
type ListHandoversUseCase struct {
	db   *gorm.DB
	repo shippingDomain.HandoverRepository
}

func NewListHandoversUseCase(db *gorm.DB, repo shippingDomain.HandoverRepository) *ListHandoversUseCase {
	return &ListHandoversUseCase{db: db, repo: repo}
}

// Execute: an empty handlerText lists every handler's.
func (uc *ListHandoversUseCase) Execute(ctx context.Context, since time.Time, handlerText string) ([]shippingDomain.Handover, error) {
	var handler *shippingDomain.HandoverHandler
	if handlerText != "" {
		h, err := shippingDomain.ParseHandoverHandler(handlerText)
		if err != nil {
			return nil, err
		}
		handler = &h
	}
	var out []shippingDomain.Handover
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.repo.ListSince(ctx, since, handler)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listHandovers: %w", err)
	}
	return out, nil
}
