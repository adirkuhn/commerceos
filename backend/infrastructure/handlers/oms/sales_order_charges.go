package oms

import (
	"context"
	"errors"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// salesOrderChargeLister is application/oms'
// ListSalesOrderChargeTotalsUseCase: a response's shipping and fee totals
// come from the order's charge lines, read once for a page of orders.
type salesOrderChargeLister interface {
	Execute(ctx context.Context, salesOrderIDs []string) (map[string]omsDomain.ChargeTotals, error)
}

var errChargesNotWired = errors.New("oms handler: sales order charges not wired (WithCharges)")

// WithCharges gives the handler the charge totals every order response
// needs.
func (h *Handler) WithCharges(charges salesOrderChargeLister) *Handler {
	h.charges = charges
	return h
}

func toGenChargeLines(lines []omsDomain.SalesOrderLineItem) *[]genoms.SalesOrderChargeLine {
	out := make([]genoms.SalesOrderChargeLine, len(lines))
	for i, l := range lines {
		out[i] = genoms.SalesOrderChargeLine{
			Id: l.ID, Kind: genoms.SalesOrderChargeKind(l.Kind), Name: l.Name,
			TotalMinorUnits: l.TotalMinorUnits, TotalTaxMinorUnits: l.TotalTaxMinorUnits, TotalIncludesTax: l.TotalIncludesTax,
			TotalExclTaxMinorUnits: l.TotalExclTax(), TotalInclTaxMinorUnits: l.TotalInclTax(),
			VatCodeId: l.VATCodeID, LedgerAccountId: l.LedgerAccountID,
		}
	}
	return &out
}

// fromGenChargeLines are the charges sent; one priced without saying
// whether its VAT is included is priced like the order's lines.
func fromGenChargeLines(in *[]genoms.CreateSalesOrderChargeLine, lines []appoms.CreateSalesOrderLineItemInput) []appoms.ChargeLineInput {
	if in == nil {
		return nil
	}
	inclusive := len(lines) == 0 || lines[0].TotalIncludesTax
	out := make([]appoms.ChargeLineInput, len(*in))
	for i, c := range *in {
		includes := inclusive
		if c.TotalIncludesTax != nil {
			includes = *c.TotalIncludesTax
		}
		out[i] = appoms.ChargeLineInput{Kind: omsDomain.LineKind(c.Kind), Name: strOrEmpty(c.Name), TotalMinorUnits: c.TotalMinorUnits,
			TotalIncludesTax: includes, VATCodeID: c.VatCodeId, LedgerAccountID: c.LedgerAccountId}
	}
	return out
}
