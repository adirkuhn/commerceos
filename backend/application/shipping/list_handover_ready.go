package shipping

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const (
	handoverDefaultPerPage = 20
	handoverMaxPerPage     = 100
)

type ListHandoverReadyInput struct {
	// Handler is "courier:<id>" or "carrier:<key>".
	Handler string
	Search  string
	Page    int
	PerPage int
}

type ListHandoverReadyResult struct {
	Packages []shippingDomain.HandoverPackage
	Total    int64
	Page     int
	PerPage  int
}

// ListHandoverReadyUseCase lists the packed orders a courier or carrier can
// take now, most recently packed first.
type ListHandoverReadyUseCase struct {
	db     *gorm.DB
	reader shippingDomain.HandoverPackageReader
}

func NewListHandoverReadyUseCase(db *gorm.DB, reader shippingDomain.HandoverPackageReader) *ListHandoverReadyUseCase {
	return &ListHandoverReadyUseCase{db: db, reader: reader}
}

func (uc *ListHandoverReadyUseCase) Execute(ctx context.Context, in ListHandoverReadyInput) (*ListHandoverReadyResult, error) {
	handler, err := shippingDomain.ParseHandoverHandler(in.Handler)
	if err != nil {
		return nil, err
	}
	page, perPage := in.Page, in.PerPage
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = handoverDefaultPerPage
	}
	if perPage > handoverMaxPerPage {
		perPage = handoverMaxPerPage
	}
	out := &ListHandoverReadyResult{Page: page, PerPage: perPage}
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		filter := shippingDomain.HandoverReadyFilter{Handler: handler, Search: strings.TrimSpace(in.Search)}
		pkgs, total, err := uc.reader.ListReady(ctx, filter, perPage, (page-1)*perPage)
		out.Packages, out.Total = pkgs, total
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listHandoverReady: %w", err)
	}
	return out, nil
}
