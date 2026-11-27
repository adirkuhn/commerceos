package oms

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// orderDraftsUC is appoms.OrderDraftsUseCase.
type orderDraftsUC interface {
	Create(ctx context.Context, content json.RawMessage) (*omsDomain.OrderDraft, error)
	Update(ctx context.Context, id string, content json.RawMessage) (*omsDomain.OrderDraft, error)
	Get(ctx context.Context, id string) (*omsDomain.OrderDraft, error)
	List(ctx context.Context) ([]omsDomain.OrderDraft, error)
	Delete(ctx context.Context, id string) error
}

// WithDrafts wires /sales-order-drafts.
func (h *Handler) WithDrafts(uc orderDraftsUC) *Handler {
	h.drafts = uc
	return h
}

func (h *Handler) ListSalesOrderDrafts(c *gin.Context) {
	list, err := h.drafts.List(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	data := make([]genoms.SalesOrderDraftSummary, len(list))
	for i, d := range list {
		data[i] = toGenDraftSummary(d)
	}
	c.JSON(http.StatusOK, genoms.SalesOrderDraftListResponse{Data: &data})
}

func (h *Handler) CreateSalesOrderDraft(c *gin.Context) {
	content, ok := bindDraftContent(c)
	if !ok {
		return
	}
	d, err := h.drafts.Create(c.Request.Context(), content)
	if err := mapError(c, err); err != nil {
		return
	}
	h.writeDraft(c, http.StatusCreated, d)
}

func (h *Handler) GetSalesOrderDraft(c *gin.Context, id genoms.Id) {
	d, err := h.drafts.Get(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	h.writeDraft(c, http.StatusOK, d)
}

func (h *Handler) UpdateSalesOrderDraft(c *gin.Context, id genoms.Id) {
	content, ok := bindDraftContent(c)
	if !ok {
		return
	}
	d, err := h.drafts.Update(c.Request.Context(), id, content)
	if err := mapError(c, err); err != nil {
		return
	}
	h.writeDraft(c, http.StatusOK, d)
}

func (h *Handler) DeleteSalesOrderDraft(c *gin.Context, id genoms.Id) {
	if err := mapError(c, h.drafts.Delete(c.Request.Context(), id)); err != nil {
		return
	}
	c.Status(http.StatusNoContent)
}

func bindDraftContent(c *gin.Context) (json.RawMessage, bool) {
	var req genoms.SalesOrderDraftInput
	if err := c.ShouldBindJSON(&req); err != nil || req.Content == nil {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "content must be a JSON object")
		return nil, false
	}
	content, err := json.Marshal(req.Content)
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return nil, false
	}
	return content, true
}

func (h *Handler) writeDraft(c *gin.Context, status int, d *omsDomain.OrderDraft) {
	var content map[string]interface{}
	_ = json.Unmarshal(d.Content, &content)
	s := toGenDraftSummary(*d)
	data := genoms.SalesOrderDraft{Id: s.Id, CustomerName: s.CustomerName, CurrencyCode: s.CurrencyCode, TotalMinorUnits: s.TotalMinorUnits,
		LineCount: s.LineCount, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt, Content: content}
	c.JSON(status, genoms.SalesOrderDraftResponse{Data: &data})
}

func toGenDraftSummary(d omsDomain.OrderDraft) genoms.SalesOrderDraftSummary {
	s := d.Summary()
	return genoms.SalesOrderDraftSummary{Id: d.ID, CustomerName: s.CustomerName, CurrencyCode: s.CurrencyCode,
		TotalMinorUnits: s.TotalMinorUnits, LineCount: s.LineCount, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt}
}
