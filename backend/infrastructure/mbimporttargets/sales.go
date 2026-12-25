package mbimporttargets

import (
	"context"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/invoices"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// Sales are the shop's invoices for the check of imported totals
// (application/mbimport.Sales, #301), through the invoices' own use cases.
type Sales struct{ invoices *appinvoices.Service }

var _ appmb.Sales = Sales{}

// NewSales wires the invoices with what their correction needs: where
// each is booked, and the periods filed.
func NewSales(db *gorm.DB, outbox eventrecord.Enqueuer) Sales {
	repo := repositories.NewInvoiceRepo(db)
	return Sales{invoices: invoicehandler.NewService(db, outbox).
		WithImportCorrection(appinvoices.ImportCorrection{Bookings: repo, Locks: repositories.NewPeriodsRepo(db)})}
}

func (s Sales) ImportedSales(ctx context.Context, ids []string) ([]appmb.ImportedSale, error) {
	got, err := s.invoices.ImportedSales(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]appmb.ImportedSale, len(got))
	for i, g := range got {
		out[i] = appmb.ImportedSale{Invoice: g.Invoice, Filed: g.Filed}
	}
	return out, nil
}

func (s Sales) CorrectImportedSale(ctx context.Context, id string, charges []invoices.LineCharge, typed bool) (*appmb.ImportedCorrection, error) {
	how := appinvoices.CorrectedFromBookkeeping
	if typed {
		how = appinvoices.CorrectedFromTyped
	}
	got, err := s.invoices.CorrectImportedSale(ctx, id, charges, how)
	if err != nil {
		return nil, err
	}
	return &appmb.ImportedCorrection{Invoice: got.Invoice, Before: got.Before, After: got.After, Changed: got.Changed}, nil
}
