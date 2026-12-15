package invoices

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// Dedupe is the production wiring of finding and merging invoices stored
// twice.
func Dedupe(db *gorm.DB) appinvoices.Dedupe {
	repo := repositories.NewInvoiceRepo(db)
	return appinvoices.Dedupe{Store: repo, Merger: repo, Bookings: repo, Locks: repositories.NewPeriodsRepo(db)}
}

// dedupeService lists and merges invoices stored twice (appinvoices.Service).
type dedupeService interface {
	SuspectedDuplicates(ctx context.Context) ([]invoices.Pair, error)
	Merge(ctx context.Context, keepID, dropID string) (*invoices.Invoice, error)
}

// mergeRefusals are a merge's refusals the shop can resolve (409).
var mergeRefusals = []error{invoices.ErrMergeIssued, invoices.ErrMergeKeepDraft, invoices.ErrMergeKindsDiffer, invoices.ErrMergeCustomers,
	invoices.ErrMergeTwoOrders, invoices.ErrMergeCurrencies, invoices.ErrMergeOverpaid, invoices.ErrMergeLocked}

func (h *Handler) ListInvoiceDuplicates(c *gin.Context) {
	if h.dedupe == nil {
		c.JSON(http.StatusOK, geninvoices.InvoiceDuplicatePairListResponse{Data: []geninvoices.InvoiceDuplicatePair{}})
		return
	}
	pairs, err := h.dedupe.SuspectedDuplicates(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]geninvoices.InvoiceDuplicatePair, len(pairs))
	for i, p := range pairs {
		reasons := make([]geninvoices.InvoiceDuplicateReason, len(p.Reasons))
		for j, r := range p.Reasons {
			reasons[j] = geninvoices.InvoiceDuplicateReason(r)
		}
		out[i] = geninvoices.InvoiceDuplicatePair{Keep: summary(p.Keep), Drop: summary(p.Drop), Reasons: reasons, Strong: p.Strong}
	}
	c.JSON(http.StatusOK, geninvoices.InvoiceDuplicatePairListResponse{Data: out})
}

func summary(s invoices.Stored) geninvoices.InvoiceDuplicateSummary {
	sources := []geninvoices.InvoiceDuplicateSource{}
	seen := map[string]bool{}
	for _, o := range s.Sources {
		if !seen[o.Source] {
			seen[o.Source] = true
			sources = append(sources, geninvoices.InvoiceDuplicateSource(o.Source))
		}
	}
	original := ""
	if s.File != nil {
		original = s.File.Name
	}
	return geninvoices.InvoiceDuplicateSummary{Id: s.ID, Number: s.Number, Status: geninvoices.InvoiceStatus(s.Status), External: s.External,
		CreditNote: s.IsCreditNote(), CustomerId: s.CustomerID, BillToName: s.BillTo.Name, Reference: s.Reference, IssueDate: date(s.IssueDate),
		Currency: s.Currency, GrossMinor: s.Gross(), PaidMinor: s.PaidMinor, Payments: s.Payments, Sends: s.Sends,
		SalesOrderId: s.SalesOrderID, OriginalName: original, Sources: sources, CreatedAt: s.CreatedAt}
}

func (h *Handler) MergeInvoices(c *gin.Context, id string) {
	var body geninvoices.MergeInput
	if err := c.ShouldBindJSON(&body); err != nil || body.DuplicateId == "" {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "duplicate_id is required")
		return
	}
	if h.dedupe == nil {
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", appinvoices.ErrDedupeOff)
		return
	}
	inv, err := h.dedupe.Merge(c.Request.Context(), id, body.DuplicateId)
	switch {
	case err == nil:
	case refused(err):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
		return
	case errors.Is(err, invoices.ErrMergeSame):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	h.respond(c, http.StatusOK, inv, err)
}

func refused(err error) bool {
	for _, r := range mergeRefusals {
		if errors.Is(err, r) {
			return true
		}
	}
	return false
}
