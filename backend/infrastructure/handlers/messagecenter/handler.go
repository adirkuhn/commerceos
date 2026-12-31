// Package messagecenter wires the admin-only (JWT) Message Center API (see
// api/messagecenter's doc comment) to its use cases.
package messagecenter

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genmc "github.com/adirkuhn/commerceos/api/messagecenter"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	appsettings "github.com/adirkuhn/commerceos/application/settings"
	appworkflows "github.com/adirkuhn/commerceos/application/workflows"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/httperrs"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type listMessageTemplatesUC interface {
	Execute(ctx context.Context) ([]mcDomain.MessageTemplate, error)
}

type createMessageTemplateUC interface {
	Execute(ctx context.Context, in appmc.CreateMessageTemplateInput) (*mcDomain.MessageTemplate, error)
}

type updateMessageTemplateUC interface {
	Execute(ctx context.Context, in appmc.UpdateMessageTemplateInput) (*mcDomain.MessageTemplate, error)
}

type deleteMessageTemplateUC interface {
	Execute(ctx context.Context, id string) error
}

type listAutomationRulesUC interface {
	Execute(ctx context.Context) ([]mcDomain.AutomationRule, error)
}

type createAutomationRuleUC interface {
	Execute(ctx context.Context, in appmc.CreateAutomationRuleInput) (*mcDomain.AutomationRule, error)
}

type updateAutomationRuleUC interface {
	Execute(ctx context.Context, in appmc.UpdateAutomationRuleInput) (*mcDomain.AutomationRule, error)
}

type deleteAutomationRuleUC interface {
	Execute(ctx context.Context, id string) error
}

type Handler struct {
	preview       previewTemplateUC
	uploadImage   uploadTemplateImageUC
	listDefaults  listTemplateDefaultsUC
	resetTemplate resetTemplateUC
	// sent-email history
	listSentEmails   listSentEmailsUC
	getSentEmail     getSentEmailUC
	deleteSentEmails deleteSentEmailsUC
	// a customer's messages and how long they are kept
	exportSentEmails        exportSentEmailsUC
	eraseSentEmails         eraseSentEmailsUC
	getSentEmailSettings    getSentEmailSettingsUC
	updateSentEmailSettings updateSentEmailSettingsUC

	getReadReceiptSettings    getReadReceiptSettingsUC
	trackingSettings          trackingSettingsUC
	overrides                 templateOverridesUC
	emailLook                 emailLookUC
	updateReadReceiptSettings updateReadReceiptSettingsUC
	listTemplates             listMessageTemplatesUC
	createTemplate            createMessageTemplateUC
	updateTemplate            updateMessageTemplateUC
	deleteTemplate            deleteMessageTemplateUC
	listRules                 listAutomationRulesUC
	createRule                createAutomationRuleUC
	updateRule                updateAutomationRuleUC
	deleteRule                deleteAutomationRuleUC
}

func NewHandler(
	list listMessageTemplatesUC, create createMessageTemplateUC, update updateMessageTemplateUC, del deleteMessageTemplateUC,
	listRules listAutomationRulesUC, createRule createAutomationRuleUC, updateRule updateAutomationRuleUC, deleteRule deleteAutomationRuleUC,
) *Handler {
	return &Handler{
		listTemplates: list, createTemplate: create, updateTemplate: update, deleteTemplate: del,
		listRules: listRules, createRule: createRule, updateRule: updateRule, deleteRule: deleteRule,
	}
}

var _ genmc.ServerInterface = (*Handler)(nil)

type previewTemplateUC interface {
	Execute(ctx context.Context, in appmc.PreviewTemplateInput) (*appmc.PreviewTemplate, error)
}
type uploadTemplateImageUC interface {
	Execute(ctx context.Context, file io.Reader) (string, error)
}

// WithTemplateTools adds the template editor's preview and image upload.
func (h *Handler) WithTemplateTools(preview previewTemplateUC, upload uploadTemplateImageUC) *Handler {
	h.preview, h.uploadImage = preview, upload
	return h
}

func (h *Handler) PreviewMessageTemplate(c *gin.Context) {
	var req genmc.PreviewMessageTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.Fail(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err.Error())
		return
	}
	out, err := h.preview.Execute(c.Request.Context(), appmc.PreviewTemplateInput{
		TriggerSubject: string(req.TriggerSubject), Subject: stringValue(req.Subject),
		Body: stringValue(req.Body), TextBody: stringValue(req.TextBody), Language: languageOf(req.Language),
		BrandColor: stringValue(req.BrandColor),
	})
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, genmc.MessageTemplatePreview{Subject: out.Subject, Html: out.HTML, Text: out.Text})
}

func (h *Handler) UploadMessageTemplateImage(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", httperrs.ErrFileRequired)
		return
	}
	f, err := file.Open()
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", httperrs.ErrUploadUnreadable)
		return
	}
	defer f.Close()
	url, err := h.uploadImage.Execute(c.Request.Context(), f)
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, gin.H{"url": url})
}

// Register wires the Message Center routes; storage keeps uploaded
// template images; mailer is the shop's email client (it says the
// address the shop's emails go out from).
func Register(rg gin.IRouter, db *gorm.DB, storage pmsDomain.FileStorage, mailer messaging.Client) {
	templateRepo := repositories.NewMessageTemplateRepo(db)
	ruleRepo := repositories.NewAutomationRuleRepo(db)
	outboxRepo := repositories.NewOutboxRepository(db)
	settings := appsettings.NewGetTenantSettingsUseCase(db, repositories.NewTenantSettingsRepo(db))
	ensureDefaults := appmc.NewEnsureMessageCenterDefaultsUseCase(db, templateRepo, ruleRepo, repositories.NewMessageCenterSetupRepo(db), outboxRepo, settings)
	h := NewHandler(
		appmc.NewListMessageTemplatesWithDefaultsUseCase(ensureDefaults, appmc.NewListMessageTemplatesUseCase(db, templateRepo)),
		appmc.NewCreateMessageTemplateUseCase(db, templateRepo, outboxRepo).WithShopLanguage(settings),
		appmc.NewUpdateMessageTemplateUseCase(db, templateRepo, outboxRepo),
		appmc.NewDeleteMessageTemplateUseCase(db, templateRepo, outboxRepo),
		appmc.NewListAutomationRulesUseCase(db, ruleRepo),
		appmc.NewCreateAutomationRuleUseCase(db, ruleRepo, templateRepo, outboxRepo),
		appmc.NewUpdateAutomationRuleUseCase(db, ruleRepo, templateRepo, outboxRepo),
		appmc.NewDeleteAutomationRuleUseCase(db, ruleRepo, outboxRepo),
	)
	emailLookRepo := repositories.NewEmailLookRepo()
	h.WithTemplateTools(
		appmc.NewPreviewTemplateUseCase(db, repositories.NewCompanyProfileRepo(db)).WithEmailLook(emailLookRepo),
		appmc.NewUploadTemplateImageUseCase(storage),
	)
	h.WithEmailLook(appmc.NewEmailLookUseCase(db, emailLookRepo, storage, outboxRepo))
	h.WithDefaults(
		appmc.NewListMessageTemplateDefaultsUseCase(settings),
		appmc.NewResetMessageTemplateUseCase(db, templateRepo, outboxRepo, settings),
	)
	sentEmailRepo := repositories.NewSentEmailRepo(db)
	h.WithSentEmails(
		appmc.NewListSentEmailsUseCase(db, sentEmailRepo),
		appmc.NewGetSentEmailUseCase(db, sentEmailRepo),
		appmc.NewDeleteSentEmailsUseCase(db, sentEmailRepo, outboxRepo),
	)
	sentEmailSettingsRepo := repositories.NewSentEmailSettingsRepo(db)
	h.WithSentEmailData(
		appmc.NewExportSentEmailsUseCase(db, sentEmailRepo),
		appmc.NewEraseSentEmailsUseCase(db, sentEmailRepo, outboxRepo),
		appmc.NewGetSentEmailSettingsUseCase(db, sentEmailSettingsRepo),
		appmc.NewUpdateSentEmailSettingsUseCase(db, sentEmailSettingsRepo, outboxRepo),
	)
	receiptSettings, mailbox := repositories.NewReadReceiptSettingsRepo(db), repositories.NewIncomingMailboxRepo(db)
	h.WithReadReceipts(
		appmc.NewGetReadReceiptSettingsUseCase(db, receiptSettings, mailer, mailbox),
		appmc.NewUpdateReadReceiptSettingsUseCase(db, receiptSettings, outboxRepo, mailer, mailbox),
	)
	h.WithTrackingSettings(appmc.NewTrackingSettingsUseCase(db, repositories.NewTrackingSettingsRepo(), outboxRepo))
	h.WithTemplateOverrides(appmc.NewTemplateOverridesUseCase(appworkflows.NewService(db, repositories.NewWorkflowRepo(db), outboxRepo)))
	genmc.RegisterHandlers(rg, h)
}

func (h *Handler) ListMessageTemplates(c *gin.Context) {
	templates, err := h.listTemplates.Execute(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	out := make([]genmc.MessageTemplate, len(templates))
	for i, t := range templates {
		out[i] = toGenTemplate(t)
	}
	h.withOverrides(c.Request.Context(), out)
	middleware.OK(c, out)
}

func (h *Handler) CreateMessageTemplate(c *gin.Context) {
	var req genmc.CreateMessageTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
		return
	}
	tmpl, err := h.createTemplate.Execute(c.Request.Context(), appmc.CreateMessageTemplateInput{
		Name: req.Name, Category: mcDomain.Category(req.Category), Channels: toDomainChannels(req.Channels),
		Subject: stringValue(req.Subject), Body: stringValue(req.Body), TextBody: stringValue(req.TextBody),
		Design: designBytes(req.Design), DefaultKey: stringValue(req.DefaultKey),
		TextLanguage: languageOf(req.TextLanguage), Translations: translationInputs(req.Translations),
	})
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenTemplate(*tmpl))
}

func (h *Handler) UpdateMessageTemplate(c *gin.Context, id genmc.Id) {
	var req genmc.UpdateMessageTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
		return
	}
	tmpl, err := h.updateTemplate.Execute(c.Request.Context(), appmc.UpdateMessageTemplateInput{
		ID: id, Name: req.Name, Category: mcDomain.Category(req.Category), Channels: toDomainChannels(req.Channels),
		Subject: stringValue(req.Subject), Body: stringValue(req.Body), TextBody: stringValue(req.TextBody),
		Design: designUpdate(req.Design), Enabled: req.Enabled,
		TextLanguage: languageOf(req.TextLanguage), Translations: optionalTranslations(req.Translations),
	})
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenTemplate(*tmpl))
}

func (h *Handler) DeleteMessageTemplate(c *gin.Context, id genmc.Id) {
	err := h.deleteTemplate.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, nil)
}

func (h *Handler) ListAutomationRules(c *gin.Context) {
	rules, err := h.listRules.Execute(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	out := make([]genmc.AutomationRule, len(rules))
	for i, r := range rules {
		out[i] = toGenRule(r)
	}
	middleware.OK(c, out)
}

func (h *Handler) CreateAutomationRule(c *gin.Context) {
	var req genmc.CreateAutomationRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
		return
	}
	rule, err := h.createRule.Execute(c.Request.Context(), appmc.CreateAutomationRuleInput{
		Name: req.Name, TriggerSubject: string(req.TriggerSubject), Conditions: toDomainConditions(req.Conditions),
		TemplateID: req.TemplateId, ChannelOverride: toDomainChannelPtr(req.ChannelOverride),
		ExtraRecipients: fromGenEmails(req.ExtraRecipients),
	})
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenRule(*rule))
}

func (h *Handler) UpdateAutomationRule(c *gin.Context, id genmc.Id) {
	var req genmc.UpdateAutomationRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
		return
	}
	rule, err := h.updateRule.Execute(c.Request.Context(), appmc.UpdateAutomationRuleInput{
		ID: id, Name: req.Name, TriggerSubject: string(req.TriggerSubject), Conditions: toDomainConditions(req.Conditions),
		TemplateID: req.TemplateId, ChannelOverride: toDomainChannelPtr(req.ChannelOverride), Enabled: req.Enabled,
		ExtraRecipients: fromGenEmails(req.ExtraRecipients),
	})
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenRule(*rule))
}

func (h *Handler) DeleteAutomationRule(c *gin.Context, id genmc.Id) {
	err := h.deleteRule.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, nil)
}

func (h *Handler) ListMessageTriggers(c *gin.Context) {
	triggers := appmc.ListTriggers()
	out := make([]genmc.MessageTrigger, len(triggers))
	for i, t := range triggers {
		out[i] = genmc.MessageTrigger{
			Subject: genmc.TriggerSubject(t.Subject), Audience: genmc.MessageTriggerAudience(t.Audience.Kind),
			HasOrder: t.OrderIDField != "", Variables: toGenVariables(t.Variables()), SampleData: t.SampleData(),
		}
		if t.SentWith != "" {
			sentWith := genmc.MessageTriggerSentWith(t.SentWith)
			out[i].SentWith = &sentWith
		}
	}
	middleware.OK(c, out)
}

func toGenVariables(vs []mcDomain.Variable) []genmc.TemplateVariable {
	out := make([]genmc.TemplateVariable, len(vs))
	for i, v := range vs {
		example := v.Example
		out[i] = genmc.TemplateVariable{
			Name: v.Name, Type: genmc.TemplateVariableType(v.Type), Example: &example, Fields: toGenVariables(v.Fields),
		}
	}
	return out
}

func toGenRule(r mcDomain.AutomationRule) genmc.AutomationRule {
	conditions := make([]genmc.Condition, len(r.Conditions))
	for i, c := range r.Conditions {
		conditions[i] = genmc.Condition{Field: c.Field, Operator: genmc.Operator(c.Operator), Value: c.Value}
	}
	var channelOverride *genmc.Channel
	if r.ChannelOverride != nil {
		v := genmc.Channel(*r.ChannelOverride)
		channelOverride = &v
	}
	return genmc.AutomationRule{
		Id: r.ID, Name: r.Name, TriggerSubject: genmc.TriggerSubject(r.TriggerSubject), Conditions: conditions,
		TemplateId: r.TemplateID, ChannelOverride: channelOverride, ExtraRecipients: toGenEmails(r.ExtraRecipients),
		Enabled: r.Enabled, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func fromGenEmails(in *[]openapi_types.Email) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(*in))
	for i, e := range *in {
		out[i] = string(e)
	}
	return out
}

func toGenEmails(in []string) []openapi_types.Email {
	out := make([]openapi_types.Email, len(in))
	for i, e := range in {
		out[i] = openapi_types.Email(e)
	}
	return out
}

func toDomainConditions(conditions *[]genmc.Condition) []mcDomain.Condition {
	if conditions == nil {
		return nil
	}
	out := make([]mcDomain.Condition, len(*conditions))
	for i, c := range *conditions {
		out[i] = mcDomain.Condition{Field: c.Field, Operator: mcDomain.Operator(c.Operator), Value: c.Value}
	}
	return out
}

func toDomainChannelPtr(ch *genmc.Channel) *messaging.Channel {
	if ch == nil {
		return nil
	}
	v := messaging.Channel(*ch)
	return &v
}

func toGenChannels(t mcDomain.MessageTemplate) []genmc.Channel {
	channels := make([]genmc.Channel, len(t.Channels))
	for i, ch := range t.Channels {
		channels[i] = genmc.Channel(ch)
	}
	return channels
}

func toGenTemplate(t mcDomain.MessageTemplate) genmc.MessageTemplate {
	out := genmc.MessageTemplate{
		Id: t.ID, Name: t.Name, Category: genmc.Category(t.Category), Channels: toGenChannels(t),
		Subject: t.Subject, Body: t.Body, TextBody: t.TextBody, Design: designMap(t.Design), DefaultKey: t.DefaultKey,
		TextLanguage: string(t.TextLanguage), Translations: toGenTexts(t.Translations),
		Enabled: t.Enabled, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
	documentEmailFields(t, &out)
	return out
}

// toGenTexts is a template's words by language, the missing ones left out.
func toGenTexts(tr map[locale.Locale]mcDomain.TemplateText) map[string]genmc.TemplateText {
	out := make(map[string]genmc.TemplateText, len(tr))
	for l, t := range tr {
		if !t.IsEmpty() {
			out[string(l)] = genmc.TemplateText{Subject: t.Subject, Body: t.Body, TextBody: t.TextBody, Design: designMap(t.Design)}
		}
	}
	return out
}

func languageOf(l *genmc.TemplateLanguage) locale.Locale {
	if l == nil {
		return ""
	}
	return locale.Locale(*l)
}

// translationInputs are a request's other languages; an unknown key is
// kept for the use case to refuse.
func translationInputs(tr *map[string]genmc.TemplateTextInput) map[locale.Locale]appmc.TranslationInput {
	if tr == nil {
		return nil
	}
	out := make(map[locale.Locale]appmc.TranslationInput, len(*tr))
	for l, t := range *tr {
		out[locale.Locale(l)] = appmc.TranslationInput{Subject: stringValue(t.Subject), Body: stringValue(t.Body),
			TextBody: stringValue(t.TextBody), Design: designUpdate(t.Design)}
	}
	return out
}

func optionalTranslations(tr *map[string]genmc.TemplateTextInput) *map[locale.Locale]appmc.TranslationInput {
	if tr == nil {
		return nil
	}
	out := translationInputs(tr)
	return &out
}

// designBytes stores the editor's project data as raw JSON (nil when none).
func designBytes(d *map[string]interface{}) []byte {
	if d == nil {
		return nil
	}
	b, err := json.Marshal(*d)
	if err != nil {
		return nil
	}
	return b
}

// designUpdate is designBytes for an update: omitted keeps the stored design.
func designUpdate(d *map[string]interface{}) *[]byte {
	if d == nil {
		return nil
	}
	b := designBytes(d)
	return &b
}

func designMap(b []byte) *map[string]interface{} {
	if len(b) == 0 {
		return nil
	}
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil
	}
	return &m
}

func toDomainChannels(channels []genmc.Channel) []messaging.Channel {
	out := make([]messaging.Channel, len(channels))
	for i, ch := range channels {
		out[i] = messaging.Channel(ch)
	}
	return out
}

func stringValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, mcDomain.ErrTemplateNotFound), errors.Is(err, mcDomain.ErrRuleNotFound), errors.Is(err, mcDomain.ErrSentEmailNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, mcDomain.ErrTemplateNameRequired), errors.Is(err, mcDomain.ErrInvalidCategory),
		errors.Is(err, mcDomain.ErrNoChannelsSelected), errors.Is(err, mcDomain.ErrInvalidChannel),
		errors.Is(err, mcDomain.ErrTemplateBodyRequired), errors.Is(err, mcDomain.ErrTemplateLanguageInvalid), errors.Is(err, mcDomain.ErrTemplateTextRequired),
		errors.Is(err, mcDomain.ErrTemplateImageTypeUnsupported), errors.Is(err, mcDomain.ErrTemplateImageTooLarge), errors.Is(err, mcDomain.ErrRuleNameRequired),
		errors.Is(err, mcDomain.ErrInvalidTriggerSubject), errors.Is(err, mcDomain.ErrTemplateIDRequired),
		errors.Is(err, mcDomain.ErrInvalidCondition), errors.Is(err, mcDomain.ErrInvalidExtraRecipient),
		errors.Is(err, mcDomain.ErrTooManyExtraRecipients),
		errors.Is(err, mcDomain.ErrUnknownDefaultTemplate), errors.Is(err, mcDomain.ErrTemplateHasNoDefault),
		errors.Is(err, mcDomain.ErrSentEmailFilter), errors.Is(err, mcDomain.ErrNoSentEmailsGiven),
		errors.Is(err, mcDomain.ErrSentEmailKeepDays), errors.Is(err, mcDomain.ErrSentEmailCustomer), errors.Is(err, mcDomain.ErrReadReceiptAddress),
		errors.Is(err, mcDomain.ErrBrandColorInvalid), errors.Is(err, mcDomain.ErrLogoTypeUnsupported), errors.Is(err, mcDomain.ErrLogoTooLarge):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
	default:
		log.Printf("messagecenter: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}
