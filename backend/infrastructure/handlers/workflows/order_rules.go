package workflows

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genworkflows "github.com/adirkuhn/commerceos/api/workflows"
	appworkflows "github.com/adirkuhn/commerceos/application/workflows"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// ruleService keeps a workflow's order -> invoice rules
// (application/workflows).
type ruleService interface {
	Rules(ctx context.Context, workflowID string) ([]workflows.OrderRule, error)
	CreateRule(ctx context.Context, workflowID string, in workflows.RuleInput) (*workflows.OrderRule, error)
	UpdateRule(ctx context.Context, id string, in workflows.RuleInput) (*workflows.OrderRule, error)
	DeleteRule(ctx context.Context, id string) error
	Options(ctx context.Context) (appworkflows.RuleOptions, error)
	RuleSettings(ctx context.Context) (workflows.RuleSettings, error)
	SaveRuleSettings(ctx context.Context, walkInName string) (workflows.RuleSettings, error)
}

func (h *Handler) ListOrderRules(c *gin.Context, id string) {
	list, err := h.rules.Rules(c.Request.Context(), id)
	if err != nil {
		failRule(c, err)
		return
	}
	data := make([]genworkflows.OrderRule, len(list))
	for i, r := range list {
		data[i] = toGenRule(r)
	}
	c.JSON(http.StatusOK, genworkflows.OrderRuleListResponse{Data: &data})
}

func (h *Handler) CreateOrderRule(c *gin.Context, id string) {
	in, ok := bindRule(c)
	if !ok {
		return
	}
	r, err := h.rules.CreateRule(c.Request.Context(), id, in)
	h.answerRule(c, http.StatusCreated, r, err)
}

func (h *Handler) UpdateOrderRule(c *gin.Context, ruleID string) {
	in, ok := bindRule(c)
	if !ok {
		return
	}
	r, err := h.rules.UpdateRule(c.Request.Context(), ruleID, in)
	h.answerRule(c, http.StatusOK, r, err)
}

func (h *Handler) DeleteOrderRule(c *gin.Context, ruleID string) {
	if err := h.rules.DeleteRule(c.Request.Context(), ruleID); err != nil {
		failRule(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) GetOrderRuleOptions(c *gin.Context) {
	o, err := h.rules.Options(c.Request.Context())
	if err != nil {
		failRule(c, err)
		return
	}
	out := genworkflows.OrderRuleOptions{Sources: []genworkflows.OrderRuleSource{}, Statuses: []genworkflows.OrderRuleStatus{},
		PaymentMethods: []genworkflows.OrderRulePaymentMethod{}}
	for _, s := range o.Sources {
		out.Sources = append(out.Sources, genworkflows.OrderRuleSource(s))
	}
	for _, s := range o.Statuses {
		out.Statuses = append(out.Statuses, genworkflows.OrderRuleStatus(s))
	}
	for _, m := range o.PaymentMethods {
		out.PaymentMethods = append(out.PaymentMethods, genworkflows.OrderRulePaymentMethod{Code: m.Code, Title: m.Title})
	}
	c.JSON(http.StatusOK, genworkflows.OrderRuleOptionsResponse{Data: &out})
}

func (h *Handler) GetOrderRuleSettings(c *gin.Context) {
	s, err := h.rules.RuleSettings(c.Request.Context())
	h.answerRuleSettings(c, s, err)
}

func (h *Handler) UpdateOrderRuleSettings(c *gin.Context) {
	var req genworkflows.OrderRuleSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	s, err := h.rules.SaveRuleSettings(c.Request.Context(), req.WalkInName)
	h.answerRuleSettings(c, s, err)
}

func (h *Handler) answerRuleSettings(c *gin.Context, s workflows.RuleSettings, err error) {
	if err != nil {
		failRule(c, err)
		return
	}
	data := genworkflows.OrderRuleSettings{WalkInName: s.WalkInName}
	c.JSON(http.StatusOK, genworkflows.OrderRuleSettingsResponse{Data: &data})
}

func bindRule(c *gin.Context) (workflows.RuleInput, bool) {
	var req genworkflows.OrderRuleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return workflows.RuleInput{}, false
	}
	sources := make([]string, len(req.Sources))
	for i, s := range req.Sources {
		sources[i] = string(s)
	}
	kinds := make([]string, len(req.PaymentKinds))
	for i, k := range req.PaymentKinds {
		kinds[i] = string(k)
	}
	return workflows.RuleInput{Name: req.Name, Enabled: req.Enabled, Sources: sources, PaymentMethods: req.PaymentMethods,
		PaymentKinds: kinds, PaymentAccounts: req.PaymentAccounts, PaidAtCheckout: req.PaidAtCheckout,
		TriggerStatus: string(req.TriggerStatus), Action: string(req.Action), SendEmail: req.SendEmail, Settle: req.Settle,
		HoldZeroVAT: req.HoldZeroVat}, true
}

func (h *Handler) answerRule(c *gin.Context, status int, r *workflows.OrderRule, err error) {
	if err != nil {
		failRule(c, err)
		return
	}
	data := toGenRule(*r)
	c.JSON(status, genworkflows.OrderRuleResponse{Data: &data})
}

func toGenRule(r workflows.OrderRule) genworkflows.OrderRule {
	sources := make([]genworkflows.OrderRuleSource, len(r.Sources))
	for i, s := range r.Sources {
		sources[i] = genworkflows.OrderRuleSource(s)
	}
	methods := r.PaymentMethods
	if methods == nil {
		methods = []string{}
	}
	kinds := make([]genworkflows.OrderRulePaymentKind, len(r.PaymentKinds))
	for i, k := range r.PaymentKinds {
		kinds[i] = genworkflows.OrderRulePaymentKind(k)
	}
	accounts := r.PaymentAccounts
	if accounts == nil {
		accounts = []string{}
	}
	var from *openapi_types.Date
	if r.ActiveFrom != nil {
		from = &openapi_types.Date{Time: time.Date(r.ActiveFrom.Year(), r.ActiveFrom.Month(), r.ActiveFrom.Day(), 0, 0, 0, 0, time.UTC)}
	}
	return genworkflows.OrderRule{Id: r.ID, WorkflowId: r.WorkflowID, Name: r.Name, Enabled: r.Enabled, Sources: sources,
		PaymentMethods: methods, PaymentKinds: kinds, PaymentAccounts: accounts, PaidAtCheckout: r.PaidAtCheckout,
		TriggerStatus: genworkflows.OrderRuleStatus(r.TriggerStatus), Action: genworkflows.OrderRuleAction(r.Action),
		SendEmail: r.SendEmail, Settle: r.Settle, HoldZeroVat: r.HoldZeroVAT, ActiveFrom: from, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func failRule(c *gin.Context, err error) {
	switch {
	case errors.Is(err, workflows.ErrRuleNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, workflows.ErrRuleNameTaken):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, workflows.ErrRuleNameRequired), errors.Is(err, workflows.ErrRuleNameTooLong), errors.Is(err, workflows.ErrRuleUnknownSource),
		errors.Is(err, workflows.ErrRuleInvalidStatus), errors.Is(err, workflows.ErrRuleInvalidAction), errors.Is(err, workflows.ErrRuleEmailNeedsIssue),
		errors.Is(err, workflows.ErrRuleBadPayment), errors.Is(err, workflows.ErrRuleSettleNeedsIssue), errors.Is(err, workflows.ErrRuleEmailNeedsSettle),
		errors.Is(err, workflows.ErrRuleWalkInNameInvalid), errors.Is(err, workflows.ErrRulePaymentAccountNotFound):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		fail(c, err)
	}
}
