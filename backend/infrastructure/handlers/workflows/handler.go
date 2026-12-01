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
	appworkflows "github.com/adirkuhn/commerceos/application/workflows"
	"github.com/adirkuhn/commerceos/domain/workflows"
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
	NextNumber(ctx context.Context, format string) (string, error)
}

// sampler fills a text in with a made-up invoice (application/documents).
type sampler interface {
	SamplePaymentText(ctx context.Context, text, lang string) (string, error)
}

type Handler struct {
	svc    service
	sample sampler
}

func NewHandler(svc service, sample sampler) *Handler { return &Handler{svc: svc, sample: sample} }

var _ genworkflows.ServerInterface = (*Handler)(nil)

// Register mounts the workflow routes on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer, sample sampler) {
	svc := appworkflows.NewService(db, repositories.NewWorkflowRepo(db), outbox).WithNumbers(repositories.NewInvoiceRepo(db))
	genworkflows.RegisterHandlers(rg, NewHandler(svc, sample))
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

func (h *Handler) SampleWorkflowText(c *gin.Context) {
	var req genworkflows.SampleTextInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	text, err := h.sample.SamplePaymentText(c.Request.Context(), req.Text, string(req.Language))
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
	in := workflows.Input{Name: req.Name, PaymentTermDays: req.PaymentTermDays, PaymentTexts: fromTexts(req.PaymentTexts)}
	if req.NumberFormat != nil {
		in.NumberFormat = *req.NumberFormat
	}
	return in, true
}

func fromTexts(t genworkflows.PaymentTexts) map[string]string {
	out := map[string]string{}
	for lang, text := range map[string]*string{"en": t.En, "nl": t.Nl, "pt-BR": t.PtBR} {
		if text != nil {
			out[lang] = *text
		}
	}
	return out
}

func toTexts(texts map[string]string) genworkflows.PaymentTexts {
	var out genworkflows.PaymentTexts
	ptr := func(lang string) *string {
		if t, ok := texts[lang]; ok {
			return &t
		}
		return nil
	}
	out.En, out.Nl, out.PtBR = ptr("en"), ptr("nl"), ptr("pt-BR")
	return out
}

func toGen(w workflows.Workflow) genworkflows.Workflow {
	standard := map[string]string{}
	for _, lang := range workflows.Languages {
		standard[lang] = workflows.StandardPaymentText(lang)
	}
	return genworkflows.Workflow{Id: w.ID, Name: w.Name, PaymentTermDays: w.PaymentTermDays, NumberFormat: string(w.NumberFormat), PaymentTexts: toTexts(w.PaymentTexts),
		StandardPaymentTexts: toTexts(standard), IsDefault: w.IsDefault, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt}
}

func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, workflows.ErrNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, workflows.ErrNameTaken), errors.Is(err, workflows.ErrDefaultNotDeleted):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, workflows.ErrNameRequired), errors.Is(err, workflows.ErrNameTooLong), errors.Is(err, workflows.ErrInvalidPaymentTerm),
		errors.Is(err, workflows.ErrInvalidLanguage), errors.Is(err, workflows.ErrTextTooLong), errors.Is(err, workflows.ErrUnknownPlaceholder),
		errors.Is(err, workflows.ErrInvalidNumberFormat):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("workflows: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
}
