package scheduler

import (
	"context"
	"log"
	"time"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type dueSends interface {
	DueSends(ctx context.Context, now time.Time) ([]invoices.SendDue, error)
}

type plannedSender interface {
	SendPlanned(ctx context.Context, invoiceID, sendID string) error
}

// RunInvoiceScheduledSendsUseCase emails, for every shop, the invoices
// planned to go out by now. One that fails (no email connection, the mail
// server) is logged and tried again on the next run; once sent it is
// recorded, so none goes twice.
type RunInvoiceScheduledSendsUseCase struct {
	sends  dueSends
	sender plannedSender
	now    func() time.Time
}

func NewRunInvoiceScheduledSendsUseCase(sends dueSends, sender plannedSender, now func() time.Time) *RunInvoiceScheduledSendsUseCase {
	return &RunInvoiceScheduledSendsUseCase{sends: sends, sender: sender, now: now}
}

func (uc *RunInvoiceScheduledSendsUseCase) Run(ctx context.Context) error {
	list, err := uc.sends.DueSends(ctx, uc.now().UTC())
	if err != nil {
		return err
	}
	for _, d := range list {
		if err := uc.sender.SendPlanned(tenant.AsTenant(ctx, d.TenantID), d.InvoiceID, d.SendID); err != nil {
			log.Printf("planned invoice email %s: %v", d.SendID, err)
		}
	}
	return nil
}
