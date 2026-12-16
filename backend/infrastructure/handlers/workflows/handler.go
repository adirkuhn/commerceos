// Package workflows serves the invoice workflows API (api/workflows).
package workflows

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genworkflows "github.com/adirkuhn/commerceos/api/workflows"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appsenders "github.com/adirkuhn/commerceos/application/senders"
	appworkflows "github.com/adirkuhn/commerceos/application/workflows"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/workflows"
	sendershandler "github.com/adirkuhn/commerceos/infrastructure/handlers/senders"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type service interface {
	List(ctx context.Context) ([]workflows.Workflow, error)
	Get(ctx context.Context, id string) (*workflows.Workflow, error)
	Create(ctx context.Context, in workflows.Input) (*workflows.Workflow, error)
	Update(ctx context.Context, id string, in workflows.Input) (*workflows.Workflow, error)
	Delete(ctx context.Context, id string) error
	SetDefault(ctx context.Context, id string) (*workflows.Workflow, error)
	SetPaymentText(ctx context.Context, id, lang, text string) (*workflows.Workflow, error)
	SetSenderIdentity(ctx context.Context, id string, identityID *string) (*workflows.Workflow, error)
	NextNumber(ctx context.Context, format string) (string, error)
}

// sampler fills a text in with a made-up invoice (application/documents).
type sampler interface {
	SamplePaymentText(ctx context.Context, text, lang string) (string, error)
	SampleReminderText(ctx context.Context, text, lang string) (string, error)
}

type Handler struct {
	svc    service
	sample sampler
	rules  ruleService
}

func NewHandler(svc service, sample sampler) *Handler { return &Handler{svc: svc, sample: sample} }

// WithRules serves the workflows' order -> invoice rules.
func (h *Handler) WithRules(r ruleService) *Handler {
	h.rules = r
	return h
}

var _ genworkflows.ServerInterface = (*Handler)(nil)

// Register mounts the workflow routes on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer, sample sampler) {
	rules := repositories.NewOrderRuleRepo(db)
	svc := appworkflows.NewService(db, repositories.NewWorkflowRepo(db), outbox).WithNumbers(repositories.NewInvoiceRepo(db)).
		WithRules(rules).WithRuleSettings(rules).WithPaymentMethods(rules).WithSenders(appsenders.NewChecker(repositories.NewSenderIdentityRepo(db)))
	genworkflows.RegisterHandlers(rg, NewHandler(svc, sample).WithRules(svc))
}

func (h *Handler) ListWorkflows(c *gin.Context) {
	list, err := h.svc.List(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	data := make([]genworkflows.Workflow, len(list))
	for i, w := range list {
		data[i] = toGen(w)
	}
	c.JSON(http.StatusOK, genworkflows.WorkflowListResponse{Data: &data})
}

func (h *Handler) GetWorkflow(c *gin.Context, id string) {
	w, err := h.svc.Get(c.Request.Context(), id)
	h.answer(c, http.StatusOK, w, err)
}

func (h *Handler) CreateWorkflow(c *gin.Context) {
	in, ok := bind(c)
	if !ok {
		return
	}
	w, err := h.svc.Create(c.Request.Context(), in)
	h.answer(c, http.StatusCreated, w, err)
}

func (h *Handler) UpdateWorkflow(c *gin.Context, id string) {
	in, ok := bind(c)
	if !ok {
		return
	}
	w, err := h.svc.Update(c.Request.Context(), id, in)
	h.answer(c, http.StatusOK, w, err)
}

func (h *Handler) DeleteWorkflow(c *gin.Context, id string) {
	if err := h.svc.Delete(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) SetDefaultWorkflow(c *gin.Context, id string) {
	w, err := h.svc.SetDefault(c.Request.Context(), id)
	h.answer(c, http.StatusOK, w, err)
}

// SetWorkflowSenderIdentity picks the sender identity the workflow's
// documents go out as; null is the company profile.
func (h *Handler) SetWorkflowSenderIdentity(c *gin.Context, id string) {
	var req genworkflows.SenderIdentityPick
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	var pick *string
	if req.SenderIdentityId != nil {
		s := req.SenderIdentityId.String()
		pick = &s
	}
	w, err := h.svc.SetSenderIdentity(c.Request.Context(), id, pick)
	h.answer(c, http.StatusOK, w, err)
}

// SetWorkflowPaymentText changes one language's payment text, as typed on
// an invoice's sheet.
func (h *Handler) SetWorkflowPaymentText(c *gin.Context, id string, language genworkflows.WorkflowLanguage) {
	var req genworkflows.PaymentTextInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	w, err := h.svc.SetPaymentText(c.Request.Context(), id, string(language), req.Text)
	h.answer(c, http.StatusOK, w, err)
}

func (h *Handler) SampleWorkflowText(c *gin.Context) {
	var req genworkflows.SampleTextInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	fill := h.sample.SamplePaymentText
	if req.Kind != nil && *req.Kind == genworkflows.Reminder {
		fill = h.sample.SampleReminderText
	}
	text, err := fill(c.Request.Context(), req.Text, string(req.Language))
	if err != nil {
		fail(c, err)
		return
	}
	var out genworkflows.SampleTextResponse
	out.Data = &struct {
		Text string `json:"text"`
	}{Text: text}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) NextWorkflowNumber(c *gin.Context, p genworkflows.NextWorkflowNumberParams) {
	number, err := h.svc.NextNumber(c.Request.Context(), p.Format)
	if err != nil {
		fail(c, err)
		return
	}
	var out genworkflows.NextNumberResponse
	out.Data = &struct {
		Number string `json:"number"`
	}{Number: number}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) answer(c *gin.Context, status int, w *workflows.Workflow, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	data := toGen(*w)
	c.JSON(status, genworkflows.WorkflowResponse{Data: &data})
}

func bind(c *gin.Context) (workflows.Input, bool) {
	var req genworkflows.WorkflowInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return workflows.Input{}, false
	}
	t := req.PaymentTexts
	in := workflows.Input{Name: req.Name, PaymentTermDays: req.PaymentTermDays, PaymentTexts: fromTexts(t.En, t.Nl, t.PtBR)}
	if req.NumberFormat != nil {
		in.NumberFormat = *req.NumberFormat
	}
	if r := req.Reminders; r != nil {
		in.Reminders = &workflows.Reminders{On: r.On, ReminderSchedule: invoices.ReminderSchedule{FirstAfterDays: r.FirstAfterDays, RepeatDays: r.RepeatDays, Max: r.Max}}
	}
	if s := req.ReminderSubjects; s != nil {
		in.ReminderSubjects = fromTexts(s.En, s.Nl, s.PtBR)
	}
	if s := req.ReminderTexts; s != nil {
		in.ReminderBodies = fromTexts(s.En, s.Nl, s.PtBR)
	}
	if s := req.EmailSubjects; s != nil {
		in.EmailSubjects = fromTexts(s.En, s.Nl, s.PtBR)
	}
	if s := req.EmailTexts; s != nil {
		in.EmailBodies = fromTexts(s.En, s.Nl, s.PtBR)
	}
	if s := req.PaidPaymentTexts; s != nil {
		in.PaidPaymentTexts = fromTexts(s.En, s.Nl, s.PtBR)
	}
	if s := req.PaidEmailSubjects; s != nil {
		in.PaidEmailSubjects = fromTexts(s.En, s.Nl, s.PtBR)
	}
	if s := req.PaidEmailTexts; s != nil {
		in.PaidEmailBodies = fromTexts(s.En, s.Nl, s.PtBR)
	}
	if q := req.Quotes; q != nil {
		in.Quotes = &workflows.QuoteSettings{Signing: q.Signing, LinkDays: q.LinkDays, ShopSignsFirst: q.ShopSignsFirst,
			AutoOrder: q.AutoOrder, OrderWarehouseID: q.OrderWarehouseId}
	}
	if s := req.QuoteEmailSubjects; s != nil {
		in.QuoteEmailSubjects = fromTexts(s.En, s.Nl, s.PtBR)
	}
	if s := req.QuoteEmailTexts; s != nil {
		in.QuoteEmailBodies = fromTexts(s.En, s.Nl, s.PtBR)
	}
	return in, true
}

// fromTexts is texts by language from the ones sent.
func fromTexts(en, nl, ptBR *string) map[string]string {
	out := map[string]string{}
	for lang, text := range map[string]*string{"en": en, "nl": nl, "pt-BR": ptBR} {
		if text != nil {
			out[lang] = *text
		}
	}
	return out
}

// byLanguage is texts as the languages' fields: en, nl and pt-BR.
func byLanguage(texts map[string]string) (en, nl, ptBR *string) {
	ptr := func(lang string) *string {
		if t, ok := texts[lang]; ok {
			return &t
		}
		return nil
	}
	return ptr("en"), ptr("nl"), ptr("pt-BR")
}

func toTexts(texts map[string]string) genworkflows.PaymentTexts {
	var out genworkflows.PaymentTexts
	out.En, out.Nl, out.PtBR = byLanguage(texts)
	return out
}

func toReminderTexts(texts map[string]string) genworkflows.ReminderTexts {
	var out genworkflows.ReminderTexts
	out.En, out.Nl, out.PtBR = byLanguage(texts)
	return out
}

// standardTexts is the standard text of each language.
func standardTexts(text func(lang string) string) map[string]string {
	out := map[string]string{}
	for _, lang := range workflows.Languages {
		out[lang] = text(lang)
	}
	return out
}

func toEmailTexts(texts map[string]string) genworkflows.EmailTexts {
	var out genworkflows.EmailTexts
	out.En, out.Nl, out.PtBR = byLanguage(texts)
	return out
}

func toQuoteEmailTexts(texts map[string]string) genworkflows.QuoteEmailTexts {
	var out genworkflows.QuoteEmailTexts
	out.En, out.Nl, out.PtBR = byLanguage(texts)
	return out
}

// standardQuoteTexts is a standard workflow's quote email text of each
// language.
func standardQuoteTexts(text func(workflows.Workflow, string) string) map[string]string {
	std := workflows.Standard("")
	return standardTexts(func(lang string) string { return text(std, lang) })
}

func toGen(w workflows.Workflow) genworkflows.Workflow {
	r, q := w.Reminders, w.Quotes
	return genworkflows.Workflow{Id: w.ID, Name: w.Name, PaymentTermDays: w.PaymentTermDays, NumberFormat: string(w.NumberFormat), PaymentTexts: toTexts(w.PaymentTexts),
		StandardPaymentTexts: toTexts(standardTexts(workflows.StandardPaymentText)),
		Reminders:            genworkflows.Reminders{On: r.On, FirstAfterDays: r.FirstAfterDays, RepeatDays: r.RepeatDays, Max: r.Max},
		ReminderSubjects:     toReminderTexts(w.ReminderSubjects), ReminderTexts: toReminderTexts(w.ReminderBodies),
		StandardReminderSubjects: toReminderTexts(standardTexts(workflows.StandardReminderSubject)),
		StandardReminderTexts:    toReminderTexts(standardTexts(workflows.StandardReminderBody)),
		EmailSubjects:            toEmailTexts(w.EmailSubjects), EmailTexts: toEmailTexts(w.EmailBodies),
		StandardEmailSubjects: toEmailTexts(standardTexts(workflows.StandardEmailSubject)),
		StandardEmailTexts:    toEmailTexts(standardTexts(workflows.StandardEmailBody)),
		PaidPaymentTexts:      toTexts(w.PaidPaymentTexts), PaidEmailSubjects: toEmailTexts(w.PaidEmailSubjects), PaidEmailTexts: toEmailTexts(w.PaidEmailBodies),
		StandardPaidPaymentTexts:  toTexts(standardTexts(workflows.StandardPaidPaymentText)),
		StandardPaidEmailSubjects: toEmailTexts(standardTexts(workflows.StandardPaidEmailSubject)),
		StandardPaidEmailTexts:    toEmailTexts(standardTexts(workflows.StandardPaidEmailBody)),
		Quotes: genworkflows.QuoteSettings{Signing: q.Signing, LinkDays: q.LinkDays, ShopSignsFirst: q.ShopSignsFirst,
			AutoOrder: q.AutoOrder, OrderWarehouseId: q.OrderWarehouseID},
		QuoteEmailSubjects: toQuoteEmailTexts(w.QuoteEmailSubjects), QuoteEmailTexts: toQuoteEmailTexts(w.QuoteEmailBodies),
		StandardQuoteEmailSubjects: toQuoteEmailTexts(standardQuoteTexts(workflows.Workflow.QuoteEmailSubject)),
		StandardQuoteEmailTexts:    toQuoteEmailTexts(standardQuoteTexts(workflows.Workflow.QuoteEmailBody)),
		IsDefault:                  w.IsDefault, SenderIdentityId: w.SenderIdentityID, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt}
}

func fail(c *gin.Context, err error) {
	if sendershandler.PickError(c, err) {
		return
	}
	switch {
	case errors.Is(err, workflows.ErrNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, workflows.ErrNameTaken), errors.Is(err, workflows.ErrDefaultNotDeleted):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, workflows.ErrNameRequired), errors.Is(err, workflows.ErrNameTooLong), errors.Is(err, workflows.ErrInvalidPaymentTerm),
		errors.Is(err, workflows.ErrInvalidLanguage), errors.Is(err, workflows.ErrTextTooLong), errors.Is(err, workflows.ErrUnknownPlaceholder),
		errors.Is(err, workflows.ErrInvalidNumberFormat), errors.Is(err, workflows.ErrInvalidReminders), errors.Is(err, workflows.ErrSubjectTooLong),
		errors.Is(err, workflows.ErrInvalidQuoteLinkDays), errors.Is(err, workflows.ErrQuoteOrderWarehouse):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("workflows: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
}
