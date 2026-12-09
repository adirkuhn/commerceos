package invoices

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// recurringService is appinvoices.Service's recurring invoices.
type recurringService interface {
	CreateRecurring(ctx context.Context, in invoices.RecurringInput) (*invoices.Recurring, error)
	UpdateRecurring(ctx context.Context, id string, in invoices.RecurringInput) (*invoices.Recurring, error)
	GetRecurring(ctx context.Context, id string) (*invoices.Recurring, error)
	ListRecurring(ctx context.Context) ([]invoices.Recurring, error)
	DeleteRecurring(ctx context.Context, id string) error
	SetRecurringActive(ctx context.Context, id string, active bool) (*invoices.Recurring, error)
}

func (h *Handler) recurring() recurringService { return h.svc.(recurringService) }

func (h *Handler) ListRecurringInvoices(c *gin.Context) {
	list, err := h.recurring().ListRecurring(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	data := make([]geninvoices.RecurringInvoice, len(list))
	for i, r := range list {
		data[i] = toGenRecurring(r)
	}
	c.JSON(http.StatusOK, geninvoices.RecurringInvoiceListResponse{Data: &data})
}

func (h *Handler) CreateRecurringInvoice(c *gin.Context) {
	in, ok := bindRecurring(c)
	if !ok {
		return
	}
	r, err := h.recurring().CreateRecurring(c.Request.Context(), in)
	writeRecurring(c, http.StatusCreated, r, err)
}

func (h *Handler) GetRecurringInvoice(c *gin.Context, id string) {
	r, err := h.recurring().GetRecurring(c.Request.Context(), id)
	writeRecurring(c, http.StatusOK, r, err)
}

func (h *Handler) UpdateRecurringInvoice(c *gin.Context, id string) {
	in, ok := bindRecurring(c)
	if !ok {
		return
	}
	r, err := h.recurring().UpdateRecurring(c.Request.Context(), id, in)
	writeRecurring(c, http.StatusOK, r, err)
}

func (h *Handler) DeleteRecurringInvoice(c *gin.Context, id string) {
	if err := h.recurring().DeleteRecurring(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) SetRecurringInvoiceActive(c *gin.Context, id string) {
	var req geninvoices.SetRecurringInvoiceActiveJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	r, err := h.recurring().SetRecurringActive(c.Request.Context(), id, req.Active)
	writeRecurring(c, http.StatusOK, r, err)
}

func writeRecurring(c *gin.Context, status int, r *invoices.Recurring, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	out := toGenRecurring(*r)
	c.JSON(status, geninvoices.RecurringInvoiceResponse{Data: &out})
}

func bindRecurring(c *gin.Context) (invoices.RecurringInput, bool) {
	var req geninvoices.RecurringInvoiceInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return invoices.RecurringInput{}, false
	}
	in := invoices.RecurringInput{CustomerID: req.CustomerId, Reference: deref(req.Reference), Currency: deref(req.Currency),
		PricesIncludeTax: req.PricesIncludeTax != nil && *req.PricesIncludeTax, PaymentTermDays: req.PaymentTermDays, WorkflowID: req.WorkflowId, Notes: deref(req.Notes),
		Every: req.Every, Unit: invoices.Unit(req.Unit), StartDate: req.StartDate.Time, AutoSend: req.AutoSend != nil && *req.AutoSend}
	if req.Language != nil {
		in.Language = string(*req.Language)
	}
	if req.LayoutId != nil {
		id := req.LayoutId.String()
		in.LayoutID = &id
	}
	if req.EndDate != nil {
		end := req.EndDate.Time
		in.EndDate = &end
	}
	for _, l := range req.Lines {
		vatID := l.VatCodeId
		in.Lines = append(in.Lines, invoices.RecurringLine{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, VATCodeID: &vatID,
			LedgerAccountID: l.LedgerAccountId})
	}
	return in, true
}

func toGenRecurring(r invoices.Recurring) geninvoices.RecurringInvoice {
	lines := make([]geninvoices.RecurringLine, len(r.Lines))
	for i, l := range r.Lines {
		lines[i] = geninvoices.RecurringLine{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, VatCodeId: deref(l.VATCodeID),
			LedgerAccountId: l.LedgerAccountID}
	}
	out := geninvoices.RecurringInvoice{Id: r.ID, CustomerId: r.CustomerID, CustomerName: r.CustomerName, Reference: r.Reference, Currency: r.Currency,
		PricesIncludeTax: r.PricesIncludeTax, Language: r.Language, PaymentTermDays: r.PaymentTermDays, WorkflowId: r.WorkflowID, Notes: r.Notes, LayoutId: r.LayoutID,
		Every: r.Every, Unit: geninvoices.RecurringInvoiceUnit(r.Unit), StartDate: openapi_types.Date{Time: r.StartDate},
		NextDate: openapi_types.Date{Time: r.NextDate}, AutoSend: r.AutoSend, Active: r.Active, Ended: r.Ended(), Lines: lines,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
	if r.EndDate != nil {
		out.EndDate = &openapi_types.Date{Time: *r.EndDate}
	}
	return out
}
