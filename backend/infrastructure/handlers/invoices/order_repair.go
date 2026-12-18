package invoices

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// OrderRepair is the production wiring of the order total repair.
func OrderRepair(db *gorm.DB) appinvoices.OrderRepair {
	repo := repositories.NewInvoiceRepo(db)
	return appinvoices.OrderRepair{Store: repo, Bookings: repo, Locks: repositories.NewPeriodsRepo(db)}
}

// repairService finds and repairs invoices that do not come to their
// order's total (appinvoices.Service).
type repairService interface {
	OrderTotalRepair(ctx context.Context) (*appinvoices.RepairReport, error)
	RepairOrderTotals(ctx context.Context, ids []string) (*appinvoices.RepairReport, error)
}

// repairRoles may run the repair: the shop's owner and admins, in their
// own shop (a super admin crossing shops would mix them).
var repairRoles = middleware.RequireRole(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin)

func (h *Handler) GetOrderTotalRepair(c *gin.Context) {
	if repairRoles(c); c.IsAborted() {
		return
	}
	r, ok := h.svc.(repairService)
	if !ok {
		fail(c, appinvoices.ErrRepairOff)
		return
	}
	report, err := r.OrderTotalRepair(c.Request.Context())
	h.repairReport(c, report, err)
}

func (h *Handler) ApplyOrderTotalRepair(c *gin.Context) {
	if repairRoles(c); c.IsAborted() {
		return
	}
	var req geninvoices.OrderTotalRepairInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	r, ok := h.svc.(repairService)
	if !ok {
		fail(c, appinvoices.ErrRepairOff)
		return
	}
	var ids []string
	if req.InvoiceIds != nil {
		ids = *req.InvoiceIds
	}
	report, err := r.RepairOrderTotals(c.Request.Context(), ids)
	h.repairReport(c, report, err)
}

func (h *Handler) repairReport(c *gin.Context, report *appinvoices.RepairReport, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	out := geninvoices.OrderTotalRepair{Checked: report.Checked, Cases: make([]geninvoices.OrderTotalRepairCase, 0, len(report.Cases))}
	for _, x := range report.Cases {
		out.Cases = append(out.Cases, geninvoices.OrderTotalRepairCase{
			Reason:    geninvoices.OrderTotalRepairCaseReason(x.Reason),
			InvoiceId: x.InvoiceID, InvoiceNumber: x.InvoiceNumber, SalesOrderId: x.SalesOrderID, OrderNumber: x.OrderNumber, Currency: x.Currency,
			OrderTotalMinor: x.OrderTotal, InvoiceTotalMinor: x.InvoiceTotal, DifferenceMinor: x.Difference(), PaidMinor: x.Paid,
			Sent: x.Sent, PeriodFiled: x.Filed, Action: geninvoices.OrderTotalRepairCaseAction(x.Action), SkipReason: geninvoices.OrderTotalRepairCaseSkipReason(x.Skip),
			Applied: x.Applied, TotalAfterMinor: x.TotalAfter, CreditNoteId: x.CreditNoteID, CreditNoteNumber: x.CreditNoteNumber,
			NewInvoiceId: x.NewInvoiceID, NewInvoiceNumber: x.NewInvoiceNumber, Error: x.Error,
		})
	}
	c.JSON(http.StatusOK, geninvoices.OrderTotalRepairResponse{Data: out})
}
