package mbimport

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/mbimport"
)

// saleCandidate is a sent sales invoice as matched against the invoices
// stored already; false for one that does not come in (a draft) or has
// no number.
func saleCandidate(raw json.RawMessage) (SaleCandidate, bool) {
	var inv mbimport.SalesInvoice
	if err := json.Unmarshal(raw, &inv); err != nil || !inv.Sent() {
		return SaleCandidate{}, false
	}
	return candidateOf(inv.ID, mbimport.Text(inv.InvoiceID), inv.Currency, inv.Total)
}

// externalSaleCandidate is a sale invoiced elsewhere, numbered by its
// reference there; false for one not in the books or without one.
func externalSaleCandidate(raw json.RawMessage) (SaleCandidate, bool) {
	var e mbimport.ExternalSalesInvoice
	if err := json.Unmarshal(raw, &e); err != nil || !e.Booked() {
		return SaleCandidate{}, false
	}
	return candidateOf(e.ID, mbimport.Text(e.Reference), e.Currency, e.Total)
}

func candidateOf(id mbimport.ID, number string, cur *string, total mbimport.Decimal) (SaleCandidate, bool) {
	if id == "" || number == "" {
		return SaleCandidate{}, false
	}
	c := SaleCandidate{SourceID: id, Number: number, Currency: currency(cur)}
	if total != "" {
		if minor, err := mbimport.Minor(total); err == nil {
			c.TotalMinor = &minor
		}
	}
	return c, true
}

// withExistingSales looks, before each batch of sales invoices, for the
// invoices already stored from any source that they are (the same number
// with the same total): one read for the batch. Such an invoice is linked,
// not stored again (linkSale).
func (r *run) withExistingSales(pick func(json.RawMessage) (SaleCandidate, bool), s stepOne) stepOne {
	before := s.before
	s.before = func(ctx context.Context, raws []json.RawMessage) error {
		r.existingSales = nil
		var in []SaleCandidate
		for _, raw := range raws {
			if c, ok := pick(raw); ok {
				in = append(in, c)
			}
		}
		if len(in) > 0 {
			found, err := r.s.d.Targets.ExistingSales(ctx, r.admin(), in)
			if err != nil {
				return err
			}
			r.existingSales = found
		}
		if before != nil {
			return before(ctx, raws)
		}
		return nil
	}
	return s
}

// linkSale takes a sales invoice in as the invoice already stored that it
// is: nothing is stored or booked again, and its PDF stays out. Its
// payments come in unless that invoice has payments already, so it is
// never paid twice. Both are noted.
func (r *run) linkSale(ctx context.Context, step string, source mbimport.ID, number string, e ExistingSale, cur string, payments []mbimport.Payment) error {
	if err := r.s.d.Targets.LinkSale(ctx, e.InvoiceID); err != nil {
		return err
	}
	if err := r.link(ctx, linkOriginal, source, e.InvoiceID); err != nil {
		return err
	}
	msg := fmt.Sprintf("invoice %q is here already with the same total; linked to it, not booked again", number)
	if hasPayment(payments) {
		if e.Paid {
			msg += "; it has payments here already, so its payments did not come in"
		} else if err := r.salePayments(ctx, step, source, cur, e.InvoiceID, payments); err != nil {
			return err
		}
	}
	return r.note(ctx, step, source, msg)
}
