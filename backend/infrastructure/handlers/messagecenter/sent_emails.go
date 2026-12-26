package messagecenter

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genmc "github.com/adirkuhn/commerceos/api/messagecenter"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type listSentEmailsUC interface {
	Execute(ctx context.Context, f mcDomain.SentEmailFilter) (*appmc.SentEmailPage, error)
}
type getSentEmailUC interface {
	Execute(ctx context.Context, id string) (*mcDomain.SentEmail, error)
}
type deleteSentEmailsUC interface {
	Execute(ctx context.Context, ids []string) (int, error)
}
type exportSentEmailsUC interface {
	Execute(ctx context.Context, customerID string) ([]mcDomain.SentEmail, error)
}
type eraseSentEmailsUC interface {
	Execute(ctx context.Context, customerID string) (int, error)
}
type getSentEmailSettingsUC interface {
	Execute(ctx context.Context) (mcDomain.SentEmailSettings, error)
}
type updateSentEmailSettingsUC interface {
	Execute(ctx context.Context, in mcDomain.SentEmailSettings) (mcDomain.SentEmailSettings, error)
}

// WithSentEmails adds the sent-email history routes.
func (h *Handler) WithSentEmails(list listSentEmailsUC, get getSentEmailUC, del deleteSentEmailsUC) *Handler {
	h.listSentEmails, h.getSentEmail, h.deleteSentEmails = list, get, del
	return h
}

// WithSentEmailData adds a customer's messages export and erasure, and
// how long the shop keeps its messages.
func (h *Handler) WithSentEmailData(export exportSentEmailsUC, erase eraseSentEmailsUC, get getSentEmailSettingsUC, update updateSentEmailSettingsUC) *Handler {
	h.exportSentEmails, h.eraseSentEmails, h.getSentEmailSettings, h.updateSentEmailSettings = export, erase, get, update
	return h
}

func (h *Handler) ListSentEmails(c *gin.Context, params genmc.ListSentEmailsParams) {
	f := mcDomain.SentEmailFilter{From: params.From, To: params.To}
	if params.Channel != nil {
		f.Channel = messaging.Channel(*params.Channel)
	}
	if params.SalesOrderId != nil {
		f.SalesOrderID = params.SalesOrderId.String()
	}
	if params.CustomerId != nil {
		f.CustomerID = params.CustomerId.String()
	}
	if params.Status != nil {
		f.Status = mcDomain.SentEmailStatus(*params.Status)
	}
	if params.Source != nil {
		f.Source = mcDomain.SentEmailSource(*params.Source)
	}
	if params.Q != nil {
		f.Query = *params.Q
	}
	if params.Page != nil {
		f.Page = *params.Page
	}
	if params.PerPage != nil {
		f.PerPage = *params.PerPage
	}
	page, err := h.listSentEmails.Execute(c.Request.Context(), f)
	if err := mapError(c, err); err != nil {
		return
	}
	items := make([]genmc.SentEmailSummary, len(page.Items))
	for i, e := range page.Items {
		items[i] = toGenSentEmailSummary(e)
	}
	middleware.OK(c, genmc.SentEmailList{Items: items, Total: page.Total, Page: page.Page, PerPage: page.PerPage})
}

func (h *Handler) GetSentEmail(c *gin.Context, id genmc.Id) {
	e, err := h.getSentEmail.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenSentEmail(*e))
}

func (h *Handler) ExportSentEmails(c *gin.Context, params genmc.ExportSentEmailsParams) {
	all, err := h.exportSentEmails.Execute(c.Request.Context(), params.CustomerId.String())
	if err := mapError(c, err); err != nil {
		return
	}
	out := make([]genmc.SentEmail, len(all))
	for i, e := range all {
		out[i] = toGenSentEmail(e)
	}
	middleware.OK(c, out)
}

func (h *Handler) EraseSentEmails(c *gin.Context) {
	var req genmc.EraseSentEmailsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
		return
	}
	customerID := req.CustomerId.String()
	if req.CustomerId == (openapi_types.UUID{}) {
		customerID = "" // left out: no customer named
	}
	n, err := h.eraseSentEmails.Execute(c.Request.Context(), customerID)
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, gin.H{"deleted": n})
}

func (h *Handler) GetSentEmailSettings(c *gin.Context) {
	s, err := h.getSentEmailSettings.Execute(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, genmc.SentEmailSettings{KeepDays: s.KeepDays})
}

func (h *Handler) UpdateSentEmailSettings(c *gin.Context) {
	var req genmc.SentEmailSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
		return
	}
	s, err := h.updateSentEmailSettings.Execute(c.Request.Context(), mcDomain.SentEmailSettings{KeepDays: req.KeepDays})
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, genmc.SentEmailSettings{KeepDays: s.KeepDays})
}

func toGenSentEmail(e mcDomain.SentEmail) genmc.SentEmail {
	s := toGenSentEmailSummary(e)
	return genmc.SentEmail{
		Id: s.Id, Source: s.Source, Channel: s.Channel, Recipient: s.Recipient, Subject: s.Subject, Status: s.Status, Reason: s.Reason,
		RuleId: s.RuleId, TemplateId: s.TemplateId, TriggerSubject: s.TriggerSubject, InvoiceId: s.InvoiceId, InvoiceNumber: s.InvoiceNumber,
		CreditNote: s.CreditNote, QuoteId: s.QuoteId, QuoteNumber: s.QuoteNumber, SalesOrderId: s.SalesOrderId, OrderNumber: s.OrderNumber,
		CustomerId: s.CustomerId, CustomerName: s.CustomerName, SentBy: s.SentBy, Language: s.Language, CreatedAt: s.CreatedAt, HtmlBody: e.HTMLBody, Reads: s.Reads,
	}
}

func (h *Handler) DeleteSentEmails(c *gin.Context) {
	var req genmc.DeleteSentEmailsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
		return
	}
	n, err := h.deleteSentEmails.Execute(c.Request.Context(), req.Ids)
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, gin.H{"deleted": n})
}

func (h *Handler) DeleteSentEmail(c *gin.Context, id genmc.Id) {
	_, err := h.deleteSentEmails.Execute(c.Request.Context(), []string{id})
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, nil)
}

func toGenSentEmailSummary(e mcDomain.SentEmail) genmc.SentEmailSummary {
	channel := e.Channel
	if channel == "" {
		channel = messaging.ChannelEmail
	}
	return genmc.SentEmailSummary{
		Id: e.ID, Source: genmc.SentEmailSource(e.Source), Channel: genmc.SentMessageChannel(channel), Recipient: e.Recipient, Subject: e.Subject,
		Status: genmc.SentEmailStatus(e.Status), Reason: e.Reason, RuleId: e.RuleID, TemplateId: e.TemplateID, TriggerSubject: e.TriggerSubject,
		InvoiceId: e.InvoiceID, InvoiceNumber: e.InvoiceNumber, CreditNote: e.CreditNote, QuoteId: e.QuoteID, QuoteNumber: e.QuoteNumber,
		SalesOrderId: e.SalesOrderID, OrderNumber: e.OrderNumber, CustomerId: e.CustomerID, CustomerName: e.CustomerName, SentBy: e.SentBy, Language: string(e.Language),
		CreatedAt: e.CreatedAt, Reads: toGenReads(e.Reads),
	}
}
