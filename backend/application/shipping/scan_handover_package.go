package shipping

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ScanHandoverPackageUseCase finds the package a scanned label barcode or
// typed order number names and checks it may go to the handler, so a
// package for another carrier or courier is refused at the scan.
type ScanHandoverPackageUseCase struct {
	db     *gorm.DB
	reader shippingDomain.HandoverPackageReader
}

func NewScanHandoverPackageUseCase(db *gorm.DB, reader shippingDomain.HandoverPackageReader) *ScanHandoverPackageUseCase {
	return &ScanHandoverPackageUseCase{db: db, reader: reader}
}

func (uc *ScanHandoverPackageUseCase) Execute(ctx context.Context, handlerText, code string) (*shippingDomain.HandoverPackage, error) {
	handler, err := shippingDomain.ParseHandoverHandler(handlerText)
	if err != nil {
		return nil, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, shippingDomain.ErrHandoverPackageNotFound
	}
	var found []shippingDomain.HandoverPackage
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		found, err = uc.reader.FindByCode(ctx, code)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("scanHandoverPackage: %w", err)
	}
	return pickHandoverPackage(found, handler)
}

// pickHandoverPackage chooses among the packages a code matched: the one
// label of the handler's carrier. None of its carrier → the first one's
// own reason (wrong carrier, handed over …), so the scan says why.
func pickHandoverPackage(found []shippingDomain.HandoverPackage, h shippingDomain.HandoverHandler) (*shippingDomain.HandoverPackage, error) {
	if len(found) == 0 {
		return nil, shippingDomain.ErrHandoverPackageNotFound
	}
	var mine []shippingDomain.HandoverPackage
	for _, p := range found {
		if h.Takes(p.Carrier) {
			mine = append(mine, p)
		}
	}
	switch len(mine) {
	case 0:
		return nil, found[0].CheckFor(h)
	case 1:
		if err := mine[0].CheckFor(h); err != nil {
			return nil, err
		}
		return &mine[0], nil
	}
	return nil, shippingDomain.ErrHandoverAmbiguousCode
}
