package invoices

import (
	"context"
	"errors"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The correction of sales invoices the bookkeeping import brought in with
// a unit price rounded to the cent (#301; application/mbimport
// CheckInvoiceTotals reads the right amounts there): what the check needs
// to know of each, and the correction in place. Never on an invoice
// booked in a closed year or filed VAT period.

// ImportCorrection is what the correction needs.
type ImportCorrection struct {
	Bookings invoices.Bookings
	Locks    Locks
}

// WithImportCorrection lets imported invoices be corrected to the amounts
// their bookkeeping charged.
func (s *Service) WithImportCorrection(c ImportCorrection) *Service {
	s.importFix = &c
	return s
}

// ErrImportCorrectionOff means the service was built without what the
// correction needs.
var ErrImportCorrectionOff = errors.New("invoices: the correction of imported invoices is not set up in this service")

// ImportedSale is an issued invoice recorded from elsewhere, and whether
// it is booked in a closed year or filed VAT period.
type ImportedSale struct {
	Invoice invoices.Invoice
	Filed   bool
}

// ImportedSales reads the invoices of ids that are issued and recorded
// from elsewhere (as the import records every sale), in one transaction;
// the others, and those not found, are left out. Nothing changes.
func (s *Service) ImportedSales(ctx context.Context, ids []string) ([]ImportedSale, error) {
	if s.importFix == nil {
		return nil, ErrImportCorrectionOff
	}
	out := []ImportedSale{}
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		lock, err := s.importFix.Locks.Lock(ctx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			inv, err := s.repo.Get(ctx, id)
			if errors.Is(err, invoices.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if !inv.External || inv.Status != invoices.Issued {
				continue
			}
			filed, err := s.filedIn(ctx, *inv, lock)
			if err != nil {
				return err
			}
			out = append(out, ImportedSale{Invoice: *inv, Filed: filed})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("importedSales: %w", err)
	}
	return out, nil
}

// filedIn says the invoice is issued or booked in a closed year or filed
// VAT period: its entry is not posted again.
func (s *Service) filedIn(ctx context.Context, inv invoices.Invoice, lock periods.Lock) (bool, error) {
	filed := periods.Lock{YearsTo: lock.YearsTo, VATTo: lock.VATTo}
	if inv.IssueDate != nil && filed.Locked(*inv.IssueDate) {
		return true, nil
	}
	booked, err := s.importFix.Bookings.BookedOn(ctx, []string{source(posting.SalesInvoice, inv.ID)})
	if err != nil {
		return false, err
	}
	for _, d := range booked {
		if filed.Locked(d) {
			return true, nil
		}
	}
	return false, nil
}

// ImportCorrected is what correcting an imported invoice did: its totals
// before and after, and Changed false when it had them already.
type ImportCorrected struct {
	Invoice invoices.Invoice
	Before  invoices.Totals
	After   invoices.Totals
	Changed bool
}

// Ways an imported invoice's right amounts were known, in the event.
const (
	CorrectedFromBookkeeping = "bookkeeping"
	CorrectedFromTyped       = "typed"
)

// CorrectImportedSale gives an imported invoice's lines, one for one, the
// amounts charged (invoices.Invoice.ChargedAs), in place: its number,
// dates, file, payments and links stay, no credit note is made and
// nothing is sent; its entry is posted again (the journal reverses the old
// one) on invoices.invoice.import_corrected. One whose totals are those
// already is left as it is, so the correction run twice changes nothing.
// how says where the amounts came from (CorrectedFrom...). Refused for an
// invoice booked in a filed period (invoices.ErrImportPeriodFiled).
func (s *Service) CorrectImportedSale(ctx context.Context, id string, charges []invoices.LineCharge, how string) (*ImportCorrected, error) {
	if s.importFix == nil {
		return nil, ErrImportCorrectionOff
	}
	var out ImportCorrected
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		next, err := inv.ChargedAs(charges)
		if err != nil {
			return err
		}
		lock, err := s.importFix.Locks.Lock(ctx)
		if err != nil {
			return err
		}
		if filed, err := s.filedIn(ctx, *inv, lock); err != nil {
			return err
		} else if filed {
			return invoices.ErrImportPeriodFiled
		}
		out = ImportCorrected{Invoice: *inv, Before: inv.Totals(), After: next.Totals()}
		if !invoices.TotalsDiffer(out.Before, out.After) {
			return nil
		}
		next.UpdatedAt = s.now().UTC()
		if err := s.repo.Update(ctx, &next); err != nil {
			return err
		}
		out.Invoice, out.Changed = next, true
		return eventrecord.Record(ctx, s.outbox, events.InvoiceImportCorrected, inv.ID, eventrecord.Data{
			"number": inv.Number, "currency": inv.Currency, "source": how,
			"gross_before_minor_units": out.Before.Gross, "gross_minor_units": out.After.Gross,
			"net_before_minor_units": out.Before.Net, "net_minor_units": out.After.Net,
			"vat_before_minor_units": out.Before.VAT, "vat_minor_units": out.After.VAT,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("correctImportedSale: %w", err)
	}
	return &out, nil
}
