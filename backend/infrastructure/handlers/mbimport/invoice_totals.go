package mbimport

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	genmb "github.com/adirkuhn/commerceos/api/mbimport"
	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// TotalsService is the check of imported invoice totals (#301;
// application/mbimport).
type TotalsService interface {
	CheckInvoiceTotals(ctx context.Context, cursor string, limit int) (*appmb.TotalCheck, error)
	CorrectInvoiceTotals(ctx context.Context, ids []string) (*appmb.TotalCheck, error)
	TypeInvoiceTotal(ctx context.Context, invoiceID string, gross int64, perRate map[int]int64) (*appmb.TotalCase, error)
}

// totalsRoles may run the check: the shop's owner and admins, in their own
// shop (a super admin crossing shops would mix them), as the order total
// repair.
var totalsRoles = middleware.RequireRole(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin)

func (h *Handler) CheckMoneybirdInvoiceTotals(c *gin.Context, params genmb.CheckMoneybirdInvoiceTotalsParams) {
	if totalsRoles(c); c.IsAborted() {
		return
	}
	cursor, limit := "", 0
	if params.Cursor != nil {
		cursor = *params.Cursor
	}
	if params.Limit != nil {
		limit = *params.Limit
	}
	got, err := h.svc.CheckInvoiceTotals(c.Request.Context(), cursor, limit)
	h.totals(c, got, err)
}

func (h *Handler) ApplyMoneybirdInvoiceTotals(c *gin.Context) {
	if totalsRoles(c); c.IsAborted() {
		return
	}
	var in genmb.MoneybirdInvoiceTotalsInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if len(in.InvoiceIds) == 0 || len(in.InvoiceIds) > appmb.MaxTotalsPage {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "invoice_ids: name 1 to 500 invoices")
		return
	}
	got, err := h.svc.CorrectInvoiceTotals(c.Request.Context(), in.InvoiceIds)
	h.totals(c, got, err)
}

func (h *Handler) TypeMoneybirdInvoiceTotal(c *gin.Context, invoiceID string) {
	if totalsRoles(c); c.IsAborted() {
		return
	}
	var in genmb.MoneybirdTypedTotal
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	var perRate map[int]int64
	if in.Rates != nil && len(*in.Rates) > 0 {
		perRate = map[int]int64{}
		for _, r := range *in.Rates {
			perRate[r.VatRateBasisPoints] += r.GrossMinor
		}
	}
	got, err := h.svc.TypeInvoiceTotal(c.Request.Context(), invoiceID, in.GrossMinor, perRate)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genmb.MoneybirdInvoiceTotalCaseResponse{Data: totalCase(*got)})
}

func (h *Handler) totals(c *gin.Context, got *appmb.TotalCheck, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	out := genmb.MoneybirdInvoiceTotals{Connected: got.Connected, Checked: got.Checked, Total: got.Total, NextCursor: got.NextCursor,
		Cases: make([]genmb.MoneybirdInvoiceTotalCase, 0, len(got.Cases))}
	for _, x := range got.Cases {
		out.Cases = append(out.Cases, totalCase(x))
	}
	c.JSON(http.StatusOK, genmb.MoneybirdInvoiceTotalsResponse{Data: out})
}

func totalCase(x appmb.TotalCase) genmb.MoneybirdInvoiceTotalCase {
	out := genmb.MoneybirdInvoiceTotalCase{InvoiceId: x.InvoiceID, Number: x.Number, Currency: x.Currency,
		Status:           genmb.MoneybirdInvoiceTotalCaseStatus(x.Status),
		BeforeGrossMinor: x.Before.Gross, BeforeNetMinor: x.Before.Net, BeforeVatMinor: x.Before.VAT,
		DifferenceMinor: x.Difference(), PaidMinor: x.Paid, State: genmb.MoneybirdInvoiceTotalCaseState(x.State),
		StateAfter: genmb.MoneybirdInvoiceTotalCaseStateAfter(x.StateAfter), BalanceAfterMinor: x.BalanceAfter,
		VatRates: append([]int{}, x.Rates...), Applied: x.Applied, Error: x.Error}
	if x.Right != nil {
		gross, net, vat := x.Right.Gross, x.Right.Net, x.Right.VAT
		out.RightGrossMinor, out.RightNetMinor, out.RightVatMinor = &gross, &net, &vat
		out.NetDifferenceMinor, out.VatDifferenceMinor = net-x.Before.Net, vat-x.Before.VAT
	}
	return out
}
