package invoices

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/application/shopday"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// maxCatchUp bounds how many invoices one schedule makes in one run, when
// the scheduler was down for a while: the rest follow on the next run.
const maxCatchUp = 24

// WithRecurring adds recurring invoices (invoices.Recurring).
func (s *Service) WithRecurring(repo invoices.RecurringRepository) *Service {
	s.recurring = repo
	return s
}

// customerEmail is where an invoice for the customer is sent.
func customerEmail(c *customersDomain.Customer) string {
	return firstOf(c.Billing.Email, c.Email)
}

func (s *Service) CreateRecurring(ctx context.Context, in invoices.RecurringInput) (*invoices.Recurring, error) {
	var out *invoices.Recurring
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		c, err := s.customers.FindByID(ctx, in.CustomerID)
		if err != nil {
			return err
		}
		if _, err := s.workflow(ctx, in.WorkflowID); err != nil {
			return err
		}
		if in.Currency == "" {
			shop, err := s.shop.Get(ctx)
			if err != nil {
				return err
			}
			in.Currency = firstOf(shop.DefaultCurrency, "EUR")
		}
		now, err := s.shopNow(ctx)
		if err != nil {
			return err
		}
		r, err := invoices.NewRecurring(tenant.IDFromContext(ctx), in, customerEmail(c), now)
		if err != nil {
			return err
		}
		if err := s.recurring.Create(ctx, r); err != nil {
			return err
		}
		out = r
		return eventrecord.Record(ctx, s.outbox, events.RecurringInvoiceCreated, r.ID, eventrecord.Data{
			"customer_id": r.CustomerID, "every": r.Every, "unit": string(r.Unit), "start_date": r.StartDate.Format("2006-01-02"), "auto_send": r.AutoSend,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("createRecurringInvoice: %w", err)
	}
	return out, nil
}

func (s *Service) UpdateRecurring(ctx context.Context, id string, in invoices.RecurringInput) (*invoices.Recurring, error) {
	var out *invoices.Recurring
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		r, err := s.recurring.Get(ctx, id)
		if err != nil {
			return err
		}
		c, err := s.customers.FindByID(ctx, in.CustomerID)
		if err != nil {
			return err
		}
		if _, err := s.workflow(ctx, in.WorkflowID); err != nil {
			return err
		}
		if in.Currency == "" {
			in.Currency = r.Currency
		}
		now, err := s.shopNow(ctx)
		if err != nil {
			return err
		}
		before := *r
		if err := r.Revise(in, customerEmail(c), now); err != nil {
			return err
		}
		if err := s.recurring.Update(ctx, r); err != nil {
			return err
		}
		out = r
		return eventrecord.Record(ctx, s.outbox, events.RecurringInvoiceUpdated, r.ID, eventrecord.NewChanges().
			Set("customer_id", before.CustomerID, r.CustomerID).
			Set("every", before.Every, r.Every).
			Set("unit", string(before.Unit), string(r.Unit)).
			Set("next_date", before.NextDate.Format("2006-01-02"), r.NextDate.Format("2006-01-02")).
			Set("auto_send", before.AutoSend, r.AutoSend).
			Set("workflow_id", before.WorkflowID, r.WorkflowID).
			Set("line_count", len(before.Lines), len(r.Lines)))
	})
	if err != nil {
		return nil, fmt.Errorf("updateRecurringInvoice: %w", err)
	}
	return out, nil
}

// SetRecurringActive pauses (false) or resumes a schedule. Resuming does
// not make what was missed while paused: the next date moves past today.
func (s *Service) SetRecurringActive(ctx context.Context, id string, active bool) (*invoices.Recurring, error) {
	var out *invoices.Recurring
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		r, err := s.recurring.Get(ctx, id)
		if err != nil {
			return err
		}
		if r.Active == active {
			out = r
			return nil
		}
		r.Active, r.UpdatedAt = active, s.now().UTC()
		if active {
			// What fell due while paused is skipped; today's still comes.
			today, err := shopday.Today(ctx, s.shop, s.now())
			if err != nil {
				return err
			}
			for r.NextDate.Before(today) {
				r.Advance()
			}
		}
		if err := s.recurring.Update(ctx, r); err != nil {
			return err
		}
		out = r
		return eventrecord.Record(ctx, s.outbox, events.RecurringInvoiceUpdated, r.ID, eventrecord.NewChanges().Set("active", !active, active))
	})
	if err != nil {
		return nil, fmt.Errorf("setRecurringInvoiceActive: %w", err)
	}
	return out, nil
}

func (s *Service) GetRecurring(ctx context.Context, id string) (*invoices.Recurring, error) {
	var out *invoices.Recurring
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.recurring.Get(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getRecurringInvoice: %w", err)
	}
	return out, nil
}

func (s *Service) ListRecurring(ctx context.Context) ([]invoices.Recurring, error) {
	var out []invoices.Recurring
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.recurring.List(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listRecurringInvoices: %w", err)
	}
	return out, nil
}

// DeleteRecurring stops a schedule for good; the invoices it made stay.
func (s *Service) DeleteRecurring(ctx context.Context, id string) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		if err := s.recurring.Delete(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.RecurringInvoiceDeleted, id)
	})
	if err != nil {
		return fmt.Errorf("deleteRecurringInvoice: %w", err)
	}
	return nil
}

// DueRecurring is every shop's schedules with an invoice to make today
// (the scheduler runs it as super admin).
func (s *Service) DueRecurring(ctx context.Context) ([]invoices.Recurring, error) {
	var out []invoices.Recurring
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), s.db, func(ctx context.Context) error {
		var err error
		// Every shop at once, so no one shop's day: a day past UTC's
		// covers every timezone ahead of it, and MakeRecurring makes only
		// what is due on the shop's own day.
		out, err = s.recurring.ListDue(ctx, dateOnly(s.now()).AddDate(0, 0, 1))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("dueRecurringInvoices: %w", err)
	}
	return out, nil
}

// MakeRecurring issues the invoices a schedule owes up to today, each on
// its own date and numbered -- never a draft -- and moves the schedule
// on, all in one transaction: an invoice is made once. ctx is the
// schedule's shop.
func (s *Service) MakeRecurring(ctx context.Context, id string) ([]invoices.Invoice, *invoices.Recurring, error) {
	var made []invoices.Invoice
	var rec *invoices.Recurring
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		if rec, err = s.recurring.Get(ctx, id); err != nil {
			return err
		}
		today, err := s.shopNow(ctx)
		if err != nil {
			return err
		}
		for i := 0; i < maxCatchUp && rec.Due(today); i++ {
			date := rec.NextDate
			customerID := rec.CustomerID
			inv := invoices.Invoice{TenantID: rec.TenantID, Status: invoices.Draft, CreatedAt: today, RecurringID: &rec.ID}
			in := DraftInput{CustomerID: &customerID, Reference: rec.Reference, Currency: rec.Currency, PricesIncludeTax: rec.PricesIncludeTax,
				Language: rec.Language, IssueDate: &date, PaymentTermDays: rec.PaymentTermDays, WorkflowID: rec.WorkflowID, Notes: rec.Notes, LayoutID: rec.LayoutID}
			for _, l := range rec.Lines {
				in.Lines = append(in.Lines, LineInput{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, VATCodeID: l.VATCodeID,
					LedgerAccountID: l.LedgerAccountID})
			}
			if err := s.fill(ctx, &inv, in); err != nil {
				return err
			}
			inv.RecurringID = &rec.ID
			if err := s.repo.Create(ctx, &inv); err != nil {
				return err
			}
			if err := s.recordCreated(ctx, inv); err != nil {
				return err
			}
			if err := s.issue(ctx, &inv, inv.WorkflowID, today, false); err != nil {
				return err
			}
			if err := s.repo.Update(ctx, &inv); err != nil {
				return err
			}
			if err := eventrecord.Record(ctx, s.outbox, events.InvoiceIssued, inv.ID,
				eventrecord.Data{"number": inv.Number, "gross_minor_units": inv.Totals().Gross, "currency": inv.Currency}); err != nil {
				return err
			}
			made = append(made, inv)
			rec.Advance()
		}
		if len(made) == 0 {
			return nil
		}
		rec.UpdatedAt = today
		return s.recurring.Update(ctx, rec)
	})
	if err != nil {
		return nil, nil, fmt.Errorf("makeRecurringInvoices: %w", err)
	}
	return made, rec, nil
}

func dateOnly(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
