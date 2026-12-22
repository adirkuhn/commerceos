package invoices

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// Reopen is what taking an issued invoice back to a draft needs, in
// production.
func Reopen(db *gorm.DB) appinvoices.Reopen {
	return appinvoices.Reopen{Facts: repositories.NewInvoiceRepo(db), Locks: repositories.NewPeriodsRepo(db)}
}

// reopenService takes issued invoices back to drafts that keep their
// number (appinvoices.Service).
type reopenService interface {
	CheckReopen(ctx context.Context, id string) error
	Reopen(ctx context.Context, id string) (*invoices.Invoice, error)
}

func (h *Handler) GetInvoiceReopen(c *gin.Context, id string) {
	r, ok := h.svc.(reopenService)
	if !ok {
		fail(c, appinvoices.ErrReopenOff)
		return
	}
	err := r.CheckReopen(c.Request.Context(), id)
	out := geninvoices.ReopenCheck{Allowed: err == nil}
	if err != nil {
		code, message, coded := errs.CodeOf(err)
		if !coded || errors.Is(err, invoices.ErrNotFound) {
			fail(c, err)
			return
		}
		out.Code, out.Message = &code, &message
	}
	c.JSON(http.StatusOK, geninvoices.ReopenCheckResponse{Data: out})
}

func (h *Handler) ReopenInvoice(c *gin.Context, id string) {
	r, ok := h.svc.(reopenService)
	if !ok {
		fail(c, appinvoices.ErrReopenOff)
		return
	}
	inv, err := r.Reopen(c.Request.Context(), id)
	h.respond(c, http.StatusOK, inv, err)
}

// reopenRefused are the refusals of a reopen, and of what a draft that
// keeps its number may not do: 409.
func reopenRefused(err error) bool {
	for _, e := range []error{invoices.ErrReopenExternal, invoices.ErrReopenOrder, invoices.ErrReopenSent, invoices.ErrReopenPaid,
		invoices.ErrReopenCredited, invoices.ErrReopenPeriodLocked, invoices.ErrNumberKept, invoices.ErrNumberKeptDate,
		invoices.ErrNumberKeptWorkflow} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}
