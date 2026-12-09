// Package customfields serves the custom fields API (api/customfields).
package customfields

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	gencf "github.com/adirkuhn/commerceos/api/customfields"
	appcf "github.com/adirkuhn/commerceos/application/customfields"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	cf "github.com/adirkuhn/commerceos/domain/customfields"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type service interface {
	Definitions(ctx context.Context, entity *cf.Entity) ([]cf.Definition, error)
	Create(ctx context.Context, in cf.Input) (*cf.Definition, error)
	Update(ctx context.Context, id string, in cf.Input) (*cf.Definition, error)
	Archive(ctx context.Context, id string) (*cf.Definition, error)
	Restore(ctx context.Context, id string) (*cf.Definition, error)
	Reorder(ctx context.Context, entity cf.Entity, ids []string) ([]cf.Definition, error)
	Values(ctx context.Context, entity cf.Entity, entityID string) ([]cf.Value, error)
	ValuesFor(ctx context.Context, entity cf.Entity, entityIDs []string) (map[string][]cf.Value, error)
	SetValues(ctx context.Context, entity cf.Entity, entityID string, raw map[string]string) ([]cf.Value, error)
}

// Handler serves the custom fields routes. modules, when set, refuses a
// record's values while the module its kind belongs to is off.
type Handler struct {
	svc     service
	modules middleware.ModuleChecker
}

func NewHandler(svc service, modules middleware.ModuleChecker) *Handler {
	return &Handler{svc: svc, modules: modules}
}

var _ gencf.ServerInterface = (*Handler)(nil)

// Register mounts the custom field routes on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer, modules middleware.ModuleChecker) {
	gencf.RegisterHandlers(rg, NewHandler(NewService(db, outbox), modules))
}

// NewService is the custom fields' use cases on the shop's database.
func NewService(db *gorm.DB, outbox eventrecord.Enqueuer) *appcf.Service {
	return appcf.NewService(db, repositories.NewCustomFieldRepo(db), outbox)
}

// moduleOf is the module a kind of record comes with.
var moduleOf = map[cf.Entity]settingsDomain.Module{
	cf.Customer: settingsDomain.ModuleContacts, cf.Supplier: settingsDomain.ModuleContacts,
	cf.Quote: settingsDomain.ModuleSales, cf.SalesOrder: settingsDomain.ModuleSales,
	cf.Invoice: settingsDomain.ModuleInvoices, cf.IncomingDocument: settingsDomain.ModuleFinancial,
}

// moduleOn answers MODULE_OFF and reports false while the module of the
// record kind is off.
func (h *Handler) moduleOn(c *gin.Context, e cf.Entity) bool {
	if h.modules == nil {
		return true
	}
	middleware.RequireModule(h.modules, moduleOf[e])(c)
	return !c.IsAborted()
}

func (h *Handler) ListCustomFields(c *gin.Context, params gencf.ListCustomFieldsParams) {
	var entity *cf.Entity
	if params.Entity != nil {
		e := cf.Entity(*params.Entity)
		entity = &e
	}
	list, err := h.svc.Definitions(c.Request.Context(), entity)
	h.answerList(c, list, err)
}

func (h *Handler) CreateCustomField(c *gin.Context) {
	var req gencf.CustomFieldCreate
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := inputOf(gencf.CustomFieldInput{Labels: req.Labels, Type: req.Type, Options: req.Options, Required: req.Required, ShowOnPdf: req.ShowOnPdf})
	in.Entity, in.Key = cf.Entity(req.Entity), req.Key
	d, err := h.svc.Create(c.Request.Context(), in)
	h.answer(c, http.StatusCreated, d, err)
}

func (h *Handler) UpdateCustomField(c *gin.Context, id openapi_types.UUID) {
	var req gencf.CustomFieldInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	d, err := h.svc.Update(c.Request.Context(), id.String(), inputOf(req))
	h.answer(c, http.StatusOK, d, err)
}

func (h *Handler) ArchiveCustomField(c *gin.Context, id openapi_types.UUID) {
	d, err := h.svc.Archive(c.Request.Context(), id.String())
	h.answer(c, http.StatusOK, d, err)
}

func (h *Handler) RestoreCustomField(c *gin.Context, id openapi_types.UUID) {
	d, err := h.svc.Restore(c.Request.Context(), id.String())
	h.answer(c, http.StatusOK, d, err)
}

func (h *Handler) ReorderCustomFields(c *gin.Context) {
	var req gencf.CustomFieldOrder
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	ids := make([]string, len(req.Ids))
	for i, id := range req.Ids {
		ids[i] = id.String()
	}
	list, err := h.svc.Reorder(c.Request.Context(), cf.Entity(req.Entity), ids)
	h.answerList(c, list, err)
}

func (h *Handler) ListCustomFieldValues(c *gin.Context, entity gencf.CustomFieldEntity, params gencf.ListCustomFieldValuesParams) {
	e := cf.Entity(entity)
	if !h.moduleOn(c, e) {
		return
	}
	ids := make([]string, len(params.Ids))
	for i, id := range params.Ids {
		ids[i] = id.String()
	}
	all, err := h.svc.ValuesFor(c.Request.Context(), e, ids)
	if err != nil {
		fail(c, err)
		return
	}
	data := map[string][]gencf.CustomFieldValue{}
	for id, vals := range all {
		if len(vals) > 0 {
			data[id] = valuesOf(vals)
		}
	}
	c.JSON(http.StatusOK, gencf.CustomFieldValueMapResponse{Data: &data})
}

func (h *Handler) GetCustomFieldValues(c *gin.Context, entity gencf.CustomFieldEntity, entityID openapi_types.UUID) {
	e := cf.Entity(entity)
	if !h.moduleOn(c, e) {
		return
	}
	vals, err := h.svc.Values(c.Request.Context(), e, entityID.String())
	h.answerValues(c, vals, err)
}

func (h *Handler) SetCustomFieldValues(c *gin.Context, entity gencf.CustomFieldEntity, entityID openapi_types.UUID) {
	e := cf.Entity(entity)
	if !h.moduleOn(c, e) {
		return
	}
	var req gencf.CustomFieldValuesInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	vals, err := h.svc.SetValues(c.Request.Context(), e, entityID.String(), req.Values)
	h.answerValues(c, vals, err)
}

func (h *Handler) answer(c *gin.Context, status int, d *cf.Definition, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	data := toGen(*d)
	c.JSON(status, gencf.CustomFieldResponse{Data: &data})
}

func (h *Handler) answerList(c *gin.Context, list []cf.Definition, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	data := make([]gencf.CustomField, len(list))
	for i, d := range list {
		data[i] = toGen(d)
	}
	c.JSON(http.StatusOK, gencf.CustomFieldListResponse{Data: &data})
}

func (h *Handler) answerValues(c *gin.Context, vals []cf.Value, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	data := valuesOf(vals)
	c.JSON(http.StatusOK, gencf.CustomFieldValuesResponse{Data: &data})
}

func valuesOf(vals []cf.Value) []gencf.CustomFieldValue {
	out := make([]gencf.CustomFieldValue, len(vals))
	for i, v := range vals {
		out[i] = gencf.CustomFieldValue{FieldId: v.DefinitionID, Value: v.String()}
	}
	return out
}

func inputOf(req gencf.CustomFieldInput) cf.Input {
	in := cf.Input{Labels: cf.Labels(req.Labels), Type: cf.Type(req.Type)}
	if req.Options != nil {
		for _, o := range *req.Options {
			in.Options = append(in.Options, cf.Option{Key: o.Key, Labels: cf.Labels(o.Labels)})
		}
	}
	if req.Required != nil {
		in.Required = *req.Required
	}
	if req.ShowOnPdf != nil {
		in.ShowOnPDF = *req.ShowOnPdf
	}
	return in
}

func toGen(d cf.Definition) gencf.CustomField {
	opts := make([]gencf.CustomFieldOption, len(d.Options))
	for i, o := range d.Options {
		opts[i] = gencf.CustomFieldOption{Key: o.Key, Labels: gencf.CustomFieldLabels(o.Labels)}
	}
	return gencf.CustomField{
		Id: d.ID, Entity: gencf.CustomFieldEntity(d.Entity), Key: d.Key, Labels: gencf.CustomFieldLabels(d.Labels), Type: gencf.CustomFieldType(d.Type),
		Options: opts, Required: d.Required, ShowOnPdf: d.ShowOnPDF, Position: d.Position, ArchivedAt: d.ArchivedAt, CreatedAt: d.CreatedAt,
		UpdatedAt: d.UpdatedAt,
	}
}

func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, cf.ErrAdminOnly):
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
	case errors.Is(err, cf.ErrNotFound), errors.Is(err, cf.ErrRecordMissing):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, cf.ErrKeyTaken), errors.Is(err, cf.ErrTypeFixed), errors.Is(err, cf.ErrOptionInUse), errors.Is(err, cf.ErrFixed):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, cf.ErrUnknownEntity), errors.Is(err, cf.ErrInvalidKey), errors.Is(err, cf.ErrLabelRequired),
		errors.Is(err, cf.ErrInvalidLabel), errors.Is(err, cf.ErrUnknownType), errors.Is(err, cf.ErrOptionsRequired),
		errors.Is(err, cf.ErrOptionsNotAllowed), errors.Is(err, cf.ErrInvalidOption), errors.Is(err, cf.ErrTooManyOptions),
		errors.Is(err, cf.ErrNoPDFForEntity), errors.Is(err, cf.ErrArchived), errors.Is(err, cf.ErrReorderMismatch),
		errors.Is(err, cf.ErrInvalidValue), errors.Is(err, cf.ErrValueTooLong), errors.Is(err, cf.ErrUnknownOption),
		errors.Is(err, cf.ErrWrongEntity):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("customfields: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
}

// RequiredError answers a document refused because required custom
// fields are empty; handled reports whether err was that.
func RequiredError(c *gin.Context, err error) (handled bool) {
	if errors.Is(err, cf.ErrRequiredMissing) {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return true
	}
	return false
}
