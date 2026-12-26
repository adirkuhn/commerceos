package oms

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// RefundsToPayUC is appoms.ListRefundsToPayUseCase.
type RefundsToPayUC interface {
	Execute(ctx context.Context, f omsDomain.RefundsToPayFilter) (omsDomain.RefundsToPayPage, error)
}

// RefundSettingsUC is appoms.AutoRefundSettingsUseCase.
type RefundSettingsUC interface {
	Get(ctx context.Context) ([]omsDomain.AutoRefundRouteSetting, error)
	Update(ctx context.Context, changes map[string]bool) ([]omsDomain.AutoRefundRouteSetting, error)
}

var (
	errRefundsToPayNotWired   = errors.New("omsHandler: refunds to pay not wired (call WithRefundsToPay)")
	errRefundSettingsNotWired = errors.New("omsHandler: refund settings not wired (call WithRefundSettings)")
)

// WithRefundsToPay wires the Refunds to pay list (#295, part 2).
func (h *Handler) WithRefundsToPay(uc RefundsToPayUC) *Handler {
	h.refundsToPay = uc
	return h
}

// WithRefundSettings wires the per-route automatic refund switches.
func (h *Handler) WithRefundSettings(uc RefundSettingsUC) *Handler {
	h.refundSettings = uc
	return h
}

// ListRefundsToPay -- see appoms.ListRefundsToPayUseCase.
func (h *Handler) ListRefundsToPay(c *gin.Context, params genoms.ListRefundsToPayParams) {
	if h.refundsToPay == nil {
		_ = mapError(c, errRefundsToPayNotWired)
		return
	}
	f := omsDomain.RefundsToPayFilter{Route: params.Route}
	if params.State != nil {
		for _, s := range *params.State {
			if !s.Valid() {
				_ = mapError(c, omsDomain.ErrRefundsToPayStateInvalid)
				return
			}
			f.States = append(f.States, omsDomain.DispatchState(s))
		}
	}
	if params.SalesChannelId != nil {
		id := params.SalesChannelId.String()
		f.SalesChannelID = &id
	}
	if params.Page != nil {
		f.Page = *params.Page
	}
	if params.PerPage != nil {
		f.PerPage = *params.PerPage
	}
	page, err := h.refundsToPay.Execute(c.Request.Context(), f)
	if err := mapError(c, err); err != nil {
		return
	}
	out := genoms.RefundToPayList{
		Refunds: make([]genoms.RefundToPay, len(page.Refunds)),
		Total:   page.Total,
		ByState: genoms.RefundToPayCounts{
			Pending: page.ByState[omsDomain.DispatchPending], ByHand: page.ByState[omsDomain.DispatchByHand],
			Failed: page.ByState[omsDomain.DispatchFailed], CheckByHand: page.ByState[omsDomain.DispatchCheckByHand],
		},
	}
	for i, r := range page.Refunds {
		out.Refunds[i] = genoms.RefundToPay{
			Refund: toGenSalesOrderRefund(r.Refund), OrderNumber: r.OrderNumber, OrderedAt: r.OrderedAt,
			CustomerId: r.CustomerID, CustomerName: r.CustomerName, PaymentMethod: r.PaymentMethod,
			SalesChannelId: r.SalesChannelID, SalesChannelName: r.SalesChannel, Origin: r.Origin, ShopOrderUrl: r.ShopOrderURL,
		}
	}
	c.JSON(http.StatusOK, genoms.RefundToPayListResponse{Data: &out})
}

func toGenRefundSettings(routes []omsDomain.AutoRefundRouteSetting) genoms.RefundSettings {
	out := genoms.RefundSettings{Routes: make([]genoms.RefundRouteSetting, len(routes))}
	for i, r := range routes {
		out.Routes[i] = genoms.RefundRouteSetting{Route: genoms.RefundRouteSettingRoute(r.Route), Automatic: r.Automatic, DefaultAutomatic: r.DefaultAutomatic}
	}
	return out
}

// GetRefundSettings -- see appoms.AutoRefundSettingsUseCase.Get.
func (h *Handler) GetRefundSettings(c *gin.Context) {
	if h.refundSettings == nil {
		_ = mapError(c, errRefundSettingsNotWired)
		return
	}
	routes, err := h.refundSettings.Get(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenRefundSettings(routes)
	c.JSON(http.StatusOK, genoms.RefundSettingsResponse{Data: &resp})
}

// maxRefundSettingsChanges is the request's maxItems.
const maxRefundSettingsChanges = 10

// UpdateRefundSettings -- see appoms.AutoRefundSettingsUseCase.Update.
func (h *Handler) UpdateRefundSettings(c *gin.Context) {
	if h.refundSettings == nil {
		_ = mapError(c, errRefundSettingsNotWired)
		return
	}
	var req genoms.UpdateRefundSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if len(req.Routes) > maxRefundSettingsChanges {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "at most 10 routes at once")
		return
	}
	changes := make(map[string]bool, len(req.Routes))
	for _, r := range req.Routes {
		changes[r.Route] = r.Automatic
	}
	routes, err := h.refundSettings.Update(c.Request.Context(), changes)
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenRefundSettings(routes)
	c.JSON(http.StatusOK, genoms.RefundSettingsResponse{Data: &resp})
}
