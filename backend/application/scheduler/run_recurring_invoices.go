package scheduler

import (
	"context"
	"log"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type recurringMaker interface {
	DueRecurring(ctx context.Context) ([]invoices.Recurring, error)
	MakeRecurring(ctx context.Context, id string) ([]invoices.Invoice, *invoices.Recurring, error)
}

type invoiceSender interface {
	SendInvoiceByItself(ctx context.Context, id string) error
}

// RunRecurringInvoicesUseCase makes, for every shop, the invoices its
// recurring invoices owe today, and sends those set to go by themselves.
// One schedule failing is logged and tried again on the next run; an
// email that fails leaves the invoice issued and unsent (it shows on the
// invoice as not sent).
type RunRecurringInvoicesUseCase struct {
	invoices recurringMaker
	sender   invoiceSender
}

func NewRunRecurringInvoicesUseCase(invoices recurringMaker, sender invoiceSender) *RunRecurringInvoicesUseCase {
	return &RunRecurringInvoicesUseCase{invoices: invoices, sender: sender}
}

func (uc *RunRecurringInvoicesUseCase) Run(ctx context.Context) error {
	due, err := uc.invoices.DueRecurring(ctx)
	if err != nil {
		return err
	}
	for _, r := range due {
		shopCtx := tenant.AsTenant(ctx, r.TenantID)
		made, rec, err := uc.invoices.MakeRecurring(shopCtx, r.ID)
		if err != nil {
			log.Printf("recurring invoice %s: %v", r.ID, err)
			continue
		}
		if rec == nil || !rec.AutoSend {
			continue
		}
		for _, inv := range made {
			if err := uc.sender.SendInvoiceByItself(shopCtx, inv.ID); err != nil {
				log.Printf("recurring invoice %s: send %s: %v", r.ID, inv.Number, err)
			}
		}
	}
	return nil
}
