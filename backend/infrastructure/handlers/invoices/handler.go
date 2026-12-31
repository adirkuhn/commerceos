// Package invoices serves the sales invoices API (api/invoices).
package invoices

import (
	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/fxhttp"

	"context"
	"errors"
	appcustomfields "github.com/adirkuhn/commerceos/application/customfields"
	customfieldshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customfields"
	vatreturnhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/vatreturn"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	"github.com/adirkuhn/commerceos/application/invoicebulk"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	apppaymentmoves "github.com/adirkuhn/commerceos/application/paymentmoves"
	appsenders "github.com/adirkuhn/commerceos/application/senders"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/domain/workflows"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
	sendershandler "github.com/adirkuhn/commerceos/infrastructure/handlers/senders"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// Service is what the handler runs (appinvoices.Service).
type Service = service

type service interface {
	CreateDraft(ctx context.Context, in appinvoices.DraftInput) (*invoices.Invoice, error)
	Preview(ctx context.Context, in appinvoices.DraftInput) (*invoices.Invoice, error)
	UpdateDraft(ctx context.Context, id string, in appinvoices.DraftInput) (*invoices.Invoice, error)
	IssueByHand(ctx context.Context, id string) (*invoices.Invoice, error)
	OrderPayment(ctx context.Context, invoiceID string) (*appinvoices.OrderPayment, error)
	SettleFromOrder(ctx context.Context, invoiceID string) (*invoices.Invoice, error)
	DeleteDraft(ctx context.Context, id string) error
	Get(ctx context.Context, id string) (*invoices.Invoice, error)
	List(ctx context.Context, f invoices.Filter, state invoices.PaymentState) ([]invoices.Invoice, int, error)
	RecordPayment(ctx context.Context, invoiceID string, in appinvoices.PaymentInput) (*invoices.Invoice, error)
	DeletePayment(ctx context.Context, invoiceID, paymentID string) (*invoices.Invoice, error)
	CreateCreditNote(ctx context.Context, invoiceID string) (*invoices.Invoice, error)
	FindBySalesOrder(ctx context.Context, salesOrderID string) (*invoices.Invoice, error)
	FromOrder(ctx context.Context, salesOrderID string) (*invoices.Invoice, error)
	SetLayout(ctx context.Context, id string, layoutID *string) (*invoices.Invoice, error)
	SetWorkflow(ctx context.Context, id string, workflowID *string) (*invoices.Invoice, error)
	SetExchangeRate(ctx context.Context, id string, micros *int64) (*invoices.Invoice, error)
	SetSenderIdentity(ctx context.Context, id string, identityID *string) (*invoices.Invoice, error)
	RecordExternal(ctx context.Context, in appinvoices.ExternalInput, file *appinvoices.Upload) (*invoices.Invoice, error)
	UpdateExternal(ctx context.Context, id string, in appinvoices.ExternalInput, file *appinvoices.Upload, dropFile bool) (*invoices.Invoice, error)
	DeleteExternal(ctx context.Context, id string) error
	ExternalOriginal(ctx context.Context, id string) (*appinvoices.Original, error)
	Reminders(ctx context.Context, invoiceID string) ([]invoices.Reminder, error)
}

// documentsUC prints and sends invoices (application/documents).
type documentsUC interface {
	InvoicePDF(ctx context.Context, id string) (*appdocuments.File, error)
	InvoicePayment(ctx context.Context, id string) (*appdocuments.Payment, error)
	DraftPayment(ctx context.Context, inv invoices.Invoice) (*appdocuments.Payment, error)
	SendReminder(ctx context.Context, id string) (*invoices.Reminder, error)
	InvoiceEmail(ctx context.Context, id string) (*appdocuments.InvoiceEmail, error)
	SendIssued(ctx context.Context, id string, in invoices.SendRequest) (*invoices.Send, error)
	InvoiceSends(ctx context.Context, id string) ([]invoices.Send, error)
	CancelSend(ctx context.Context, invoiceID, sendID string) (*invoices.Send, error)
	InvoiceUBL(ctx context.Context, id string) (*appdocuments.File, error)
}

type Handler struct {
	svc service
	// dedupe lists and merges invoices stored twice; nil when svc does
	// not (the list is then empty).
	dedupe dedupeService
	docs   documentsUC
	bulk   *invoicebulk.Service
	now    func() time.Time
	// removal deletes payments (WithPaymentRemoval); nil: svc does.
	removal paymentRemoval
	// refundCredits makes a refund's credit note; nil when svc does not.
	refundCredits refundCreditMaker
	// pastOrders invoices past orders in bulk; nil when svc does not.
	pastOrders pastOrderInvoicer
	// moves moves booked payments between money accounts; nil: not wired.
	moves paymentMover
}

func NewHandler(svc service, docs documentsUC) *Handler {
	h := &Handler{svc: svc, docs: docs, bulk: invoicebulk.New(svc, docs), now: time.Now}
	if d, ok := svc.(dedupeService); ok {
		h.dedupe = d
	}
	if r, ok := svc.(refundCreditMaker); ok {
		h.refundCredits = r
	}
	if p, ok := svc.(pastOrderInvoicer); ok {
		h.pastOrders = p
	}
	return h
}

// WithClock sets what "today" is for overdue, for tests.
func (h *Handler) WithClock(now func() time.Time) *Handler {
	h.now = now
	h.bulk.WithClock(now)
	return h
}

// orderLines reads an order and its lines from their two repositories.
type orderLines struct {
	*repositories.SalesOrderRepo
	lines *repositories.SalesOrderLineItemRepo
}

func (o orderLines) ListAllBySalesOrder(ctx context.Context, id string) ([]oms.SalesOrderLineItem, error) {
	return o.lines.ListAllBySalesOrder(ctx, id)
}

// NewService is the production invoice service, recurring invoices
// included (also the scheduler's). Issued invoices keep their payment text
// as printed (documents fills it in; it sends no mail for this).
func NewService(db *gorm.DB, outbox eventrecord.Enqueuer) *appinvoices.Service {
	repo := repositories.NewInvoiceRepo(db)
	// The documents service fills in the payment texts and says which email
	// a planned send still says (#409).
	docs := dochttp.NewService(db, outbox, nil, "")
	return appinvoices.NewService(db, repo, repositories.NewCustomerRepo(db),
		orderLines{repositories.NewSalesOrderRepo(db), repositories.NewSalesOrderLineItemRepo(db)},
		repositories.NewVATCodeRepo(db), repositories.NewTenantSettingsRepo(db), outbox).
		WithRecurring(repositories.NewRecurringInvoiceRepo(db)).
		WithWorkflows(repositories.NewWorkflowRepo(db)).
		WithPaymentTexts(docs).
		WithEmailTexts(docs).
		WithReminders(repositories.NewInvoiceReminderRepo(db)).
		WithSends(repositories.NewInvoiceSendRepo(db)).
		WithOSS(vatreturnhandler.NewService(db, outbox)).
		WithSenders(appsenders.NewChecker(repositories.NewSenderIdentityRepo(db))).
		WithRates(repositories.NewExchangeRateRepo(db)).
		WithOrderLinks(repo).
		WithDedupe(Dedupe(db)).
		WithOrderRepair(OrderRepair(db)).
		WithReopen(Reopen(db)).
		WithPaymentRefs(repositories.NewPaymentDedupeRepo(db)).
		WithOrderRefunds(repositories.NewSalesOrderRefundRepo(db)).
		WithRefundCredits(repositories.NewSalesOrderRefundRepo(db)).
		WithAddedLines(repositories.NewInvoiceAddedLineRepo()).
		WithPastOrders(repositories.NewPastOrdersRepo()).
		WithOrderPayments(appinvoices.OrderPayments{Bookings: repositories.NewPaymentMethodRepo(db),
			Origins: appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)), Locks: repositories.NewPeriodsRepo(db)})
}

// Register mounts the invoice routes on rg; files keeps external
// invoices' originals. Issuing by hand (one or in bulk) checks the
// shop's required custom fields; automations do not.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer, docs documentsUC, files pms.FileStorage) {
	svc := NewService(db, outbox).WithFiles(files).WithCustomFields(appcustomfields.NewRequired(repositories.NewCustomFieldRepo(db)))
	moves := apppaymentmoves.NewService(db, repositories.NewBankingRepo(db), repositories.NewPaymentMovesRepo(), repositories.NewPeriodsRepo(db), outbox)
	geninvoices.RegisterHandlers(rg, NewHandler(svc, docs).WithPaymentRemoval(PaymentRemoval(db, outbox, svc)).WithPaymentMoves(moves))
}

func (h *Handler) ListInvoices(c *gin.Context, p geninvoices.ListInvoicesParams) {
	ctx := c.Request.Context()
	if p.SalesOrderId != nil {
		inv, err := h.svc.FindBySalesOrder(ctx, *p.SalesOrderId)
		switch {
		case errors.Is(err, invoices.ErrNotFound):
			h.list(c, nil, 0, 1, invoicePerPage)
		case err != nil:
			fail(c, err)
		default:
			h.list(c, []invoices.Invoice{*inv}, 1, 1, invoicePerPage)
		}
		return
	}
	f := invoices.Filter{Query: deref(p.Q), CustomerID: deref(p.CustomerId), RecurringID: deref(p.RecurringInvoiceId), External: p.External,
		Page: 1, PerPage: invoicePerPage}
	if p.Page != nil && *p.Page > 0 {
		f.Page = *p.Page
	}
	if p.PerPage != nil && *p.PerPage > 0 {
		f.PerPage = min(*p.PerPage, invoiceMaxPerPage)
	}
	if p.Status != nil {
		f.Status = invoices.Status(*p.Status)
	}
	if p.RulePaymentFailed != nil {
		f.RulePaymentFailed = *p.RulePaymentFailed
	}
	state := invoices.StateNone
	if p.State != nil {
		state = invoices.PaymentState(*p.State)
	}
	list, total, err := h.svc.List(ctx, f, state)
	if err != nil {
		fail(c, err)
		return
	}
	h.list(c, list, total, f.Page, f.PerPage)
}

// invoicePerPage and invoiceMaxPerPage are the contract's per_page
// default and maximum.
const (
	invoicePerPage    = 50
	invoiceMaxPerPage = 200
)

func (h *Handler) list(c *gin.Context, list []invoices.Invoice, total, page, perPage int) {
	resp := geninvoices.InvoiceListResponse{Data: make([]geninvoices.Invoice, 0, len(list))}
	for _, inv := range list {
		resp.Data = append(resp.Data, h.toGen(inv))
	}
	resp.Meta.Total, resp.Meta.Page, resp.Meta.PerPage = total, page, perPage
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) CreateInvoice(c *gin.Context) {
	var req geninvoices.DraftInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	inv, err := h.svc.CreateDraft(c.Request.Context(), toDraftInput(req))
	h.respond(c, http.StatusCreated, inv, err)
}

func (h *Handler) InvoiceSalesOrder(c *gin.Context) {
	var req geninvoices.InvoiceSalesOrderJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	inv, err := h.svc.FromOrder(c.Request.Context(), req.SalesOrderId)
	h.respond(c, http.StatusCreated, inv, err)
}

func (h *Handler) GetInvoice(c *gin.Context, id string) {
	inv, err := h.svc.Get(c.Request.Context(), id)
	h.respond(c, http.StatusOK, inv, err)
}

func (h *Handler) UpdateInvoice(c *gin.Context, id string) {
	var req geninvoices.DraftInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	inv, err := h.svc.UpdateDraft(c.Request.Context(), id, toDraftInput(req))
	h.respond(c, http.StatusOK, inv, err)
}

func (h *Handler) DeleteInvoice(c *gin.Context, id string) {
	if err := h.svc.DeleteDraft(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": nil, "error": nil})
}

func (h *Handler) IssueInvoice(c *gin.Context, id string) {
	inv, err := h.svc.IssueByHand(c.Request.Context(), id)
	h.respond(c, http.StatusOK, inv, err)
}

func (h *Handler) GetInvoiceOrderPayment(c *gin.Context, id string) {
	p, err := h.svc.OrderPayment(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	data := geninvoices.OrderPayment{State: geninvoices.OrderPaymentState(p.State), Method: p.Method, MethodName: p.MethodName, Channel: p.Channel,
		OrderNumber: p.OrderNumber, AmountMinor: p.AmountMinor, OrderTotalMinor: p.OrderTotalMinor, Note: p.Note}
	if !p.PaidOn.IsZero() {
		data.PaidOn = &openapi_types.Date{Time: p.PaidOn}
	}
	c.JSON(http.StatusOK, geninvoices.OrderPaymentResponse{Data: &data})
}

func (h *Handler) RecordInvoiceOrderPayment(c *gin.Context, id string) {
	inv, err := h.svc.SettleFromOrder(c.Request.Context(), id)
	h.respond(c, http.StatusOK, inv, err)
}

func (h *Handler) RecordInvoicePayment(c *gin.Context, id string) {
	var req geninvoices.PaymentInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	inv, err := h.svc.RecordPayment(c.Request.Context(), id, appinvoices.PaymentInput{
		PaidOn: req.PaidOn.Time, AmountMinor: req.AmountMinor, Note: deref(req.Note),
	})
	h.respond(c, http.StatusCreated, inv, err)
}

func (h *Handler) DeleteInvoicePayment(c *gin.Context, id string, paymentID string) {
	if h.removal == nil {
		inv, err := h.svc.DeletePayment(c.Request.Context(), id, paymentID)
		h.respond(c, http.StatusOK, inv, err)
		return
	}
	userID := ""
	if claims := middleware.ClaimsFromGin(c); claims != nil {
		userID = claims.UserID
	}
	if err := h.removal.RemoveFromInvoice(c.Request.Context(), id, paymentID, userID); err != nil {
		fail(c, err)
		return
	}
	inv, err := h.svc.Get(c.Request.Context(), id)
	h.respond(c, http.StatusOK, inv, err)
}

func (h *Handler) CreditInvoice(c *gin.Context, id string) {
	inv, err := h.svc.CreateCreditNote(c.Request.Context(), id)
	h.respond(c, http.StatusCreated, inv, err)
}

func (h *Handler) respond(c *gin.Context, status int, inv *invoices.Invoice, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	out := h.toGen(*inv)
	c.JSON(status, geninvoices.InvoiceResponse{Data: &out})
}

func toDraftInput(r geninvoices.DraftInput) appinvoices.DraftInput {
	in := appinvoices.DraftInput{
		CustomerID: r.CustomerId, Reference: deref(r.Reference), Currency: deref(r.Currency), Notes: deref(r.Notes),
		PricesIncludeTax: r.PricesIncludeTax != nil && *r.PricesIncludeTax, PaymentTermDays: r.PaymentTermDays, WorkflowID: r.WorkflowId,
	}
	if r.LayoutId != nil {
		id := r.LayoutId.String()
		in.LayoutID = &id
	}
	if r.Language != nil {
		in.Language = string(*r.Language)
	}
	if r.IssueDate != nil {
		d := r.IssueDate.Time
		in.IssueDate = &d
	}
	if b := r.BillTo; b != nil {
		in.BillTo = &invoices.BillTo{
			Name: b.Name, Attention: b.Attention, Address1: b.Address1, Address2: b.Address2, Postcode: b.Postcode,
			City: b.City, Country: b.Country, Email: b.Email, VATNumber: b.VatNumber,
		}
	}
	if r.Lines != nil {
		for _, l := range *r.Lines {
			in.Lines = append(in.Lines, appinvoices.LineInput{
				ID: deref(l.Id), Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor,
				VATCodeID: l.VatCodeId, ProductID: l.ProductId, SKUID: l.SkuId, LedgerAccountID: l.LedgerAccountId,
			})
		}
	}
	return in
}

func (h *Handler) toGen(inv invoices.Invoice) geninvoices.Invoice {
	b := inv.BillTo
	lines := make([]geninvoices.Line, 0, len(inv.Lines))
	for _, l := range inv.Lines {
		lines = append(lines, geninvoices.Line{
			Id: l.ID, Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor,
			UnitPrice: invoices.DecimalE4(l.UnitPriceE4(inv.PricesIncludeTax)),
			VatCodeId: l.VATCodeID, VatRateBasisPoints: l.VATRateBasisPoints, ProductId: l.ProductID, SkuId: l.SKUID,
			LedgerAccountId: l.LedgerAccountID, AmountMinor: inv.LineAmount(l), NetMinor: l.NetMinor, VatMinor: l.VATMinor,
		})
	}
	t := inv.Totals()
	byRate := make([]geninvoices.RateTotal, 0, len(t.ByRate))
	for _, r := range t.ByRate {
		byRate = append(byRate, geninvoices.RateTotal{RateBasisPoints: r.RateBasisPoints, NetMinor: r.Net, VatMinor: r.VAT})
	}
	today := h.now()
	payments := make([]geninvoices.Payment, 0, len(inv.Payments))
	for _, p := range inv.Payments {
		payments = append(payments, geninvoices.Payment{
			Id: p.ID, PaidOn: openapi_types.Date{Time: p.PaidOn}, AmountMinor: p.AmountMinor, Note: p.Note, CreatedAt: p.CreatedAt,
			BankTransactionId: p.BankTransactionID, BankLink: geninvoices.PaymentBankLink(p.BankLink), Refund: paymentRefund(p.Refund),
		})
	}
	notes := make([]geninvoices.CreditNoteRef, 0, len(inv.CreditNotes))
	for _, n := range inv.CreditNotes {
		notes = append(notes, geninvoices.CreditNoteRef{Id: n.ID, Number: n.Number, IssueDate: openapi_types.Date{Time: n.IssueDate}, GrossMinor: n.GrossMinor})
	}
	var settlement *geninvoices.Settlement
	if st := inv.Settlement(today); st.State != invoices.StateNone {
		settlement = &geninvoices.Settlement{
			CreditedMinor: st.Credited, PaidMinor: st.Paid, BalanceMinor: st.Balance, State: geninvoices.PaymentState(st.State),
		}
	}
	return geninvoices.Invoice{
		Id: inv.ID, Number: inv.Number, Status: geninvoices.InvoiceStatus(inv.Status), Overdue: inv.Overdue(today), RemindersSent: inv.RemindersSent, SentAt: inv.SentAt,
		External: inv.External, FileName: fileName(inv.File),
		CreditsInvoiceId: inv.CreditsInvoiceID, CreditsInvoiceNumber: inv.CreditsNumber,
		LinesEdited: &inv.LinesEdited, RefundReview: &inv.RefundReview, CreditedRefunds: creditedRefunds(inv.CreditedRefunds),
		Payments: payments, CreditNotes: notes, Settlement: settlement,
		CustomerId: inv.CustomerID, SalesOrderId: inv.SalesOrderID,
		BillTo: geninvoices.BillTo{
			Name: b.Name, Attention: b.Attention, Address1: b.Address1, Address2: b.Address2, Postcode: b.Postcode,
			City: b.City, Country: b.Country, Email: b.Email, VatNumber: b.VATNumber,
		},
		Reference: inv.Reference, Currency: inv.Currency, PricesIncludeTax: inv.PricesIncludeTax,
		ExchangeRate: fxhttp.Rate(inv.FXRateMicros), GrossInShopCurrency: fxhttp.InShopCurrency(t.Gross, inv.FXRateMicros),
		Language: geninvoices.InvoiceLanguage(inv.Language), IssueDate: date(inv.IssueDate), DueDate: date(inv.DueDate),
		PaymentTermDays: inv.PaymentTermDays, WorkflowId: inv.WorkflowID, PaymentReference: inv.PaymentReference(), Notes: inv.Notes, LayoutId: inv.LayoutID, SenderIdentityId: inv.SenderIdentityID, RecurringInvoiceId: inv.RecurringID, Lines: lines,
		Totals:    geninvoices.Totals{NetMinor: t.Net, VatMinor: t.VAT, GrossMinor: t.Gross, ByRate: byRate},
		CreatedAt: inv.CreatedAt, UpdatedAt: inv.UpdatedAt,
	}
}

// paymentRefund is the order refund a payment records paid back; nil for
// none.
func paymentRefund(r *invoices.PaymentRefund) *geninvoices.PaymentRefund {
	if r == nil {
		return nil
	}
	return &geninvoices.PaymentRefund{Id: r.ID, SalesOrderId: r.SalesOrderID, OrderNumber: r.OrderNumber, ItemName: r.ItemName, Quantity: r.Quantity}
}

func fileName(f *invoices.ExternalFile) *string {
	if f == nil {
		return nil
	}
	name := f.Name
	return &name
}

func date(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	return &openapi_types.Date{Time: *t}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (h *Handler) GetInvoicePdf(c *gin.Context, id string) {
	f, err := h.docs.InvoicePDF(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	dochttp.WritePDF(c, f)
}

func (h *Handler) GetInvoicePayment(c *gin.Context, id string) {
	p, err := h.docs.InvoicePayment(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	writePayment(c, p)
}

func (h *Handler) PreviewInvoicePayment(c *gin.Context) {
	var req geninvoices.DraftInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	inv, err := h.svc.Preview(c.Request.Context(), toDraftInput(req))
	if err != nil {
		fail(c, err)
		return
	}
	p, err := h.docs.DraftPayment(c.Request.Context(), *inv)
	if err != nil {
		fail(c, err)
		return
	}
	writePayment(c, p)
}

func writePayment(c *gin.Context, p *appdocuments.Payment) {
	data := geninvoices.InvoicePayment{Text: p.Text, Reference: p.Reference, Provisional: p.Provisional, WorkflowName: p.Workflow.Name,
		Language: geninvoices.InvoicePaymentLanguage(p.Language), Template: p.Template, Editable: p.Editable, SaysPaid: p.SaysPaid}
	if p.Workflow.ID != "" {
		data.WorkflowId = &p.Workflow.ID
	}
	c.JSON(http.StatusOK, geninvoices.InvoicePaymentResponse{Data: &data})
}

func (h *Handler) SetInvoiceWorkflow(c *gin.Context, id string) {
	var req geninvoices.SetInvoiceWorkflowJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	inv, err := h.svc.SetWorkflow(c.Request.Context(), id, req.WorkflowId)
	h.respond(c, http.StatusOK, inv, err)
}

func (h *Handler) SetInvoiceLayout(c *gin.Context, id string) {
	var req geninvoices.SetInvoiceLayoutJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	var layoutID *string
	if req.LayoutId != nil {
		v := req.LayoutId.String()
		layoutID = &v
	}
	inv, err := h.svc.SetLayout(c.Request.Context(), id, layoutID)
	h.respond(c, http.StatusOK, inv, err)
}

// SetInvoiceExchangeRate types in the rate a draft in another currency is
// issued at.
func (h *Handler) SetInvoiceExchangeRate(c *gin.Context, id string) {
	var req geninvoices.SetInvoiceExchangeRateJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	micros, err := fxhttp.ParseRate(req.ExchangeRate)
	if err != nil {
		fail(c, err)
		return
	}
	inv, err := h.svc.SetExchangeRate(c.Request.Context(), id, micros)
	h.respond(c, http.StatusOK, inv, err)
}

// SetInvoiceSenderIdentity picks the sender identity a draft goes out as.
func (h *Handler) SetInvoiceSenderIdentity(c *gin.Context, id string) {
	var req geninvoices.SetInvoiceSenderIdentityJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	var pick *string
	if req.SenderIdentityId != nil {
		v := req.SenderIdentityId.String()
		pick = &v
	}
	inv, err := h.svc.SetSenderIdentity(c.Request.Context(), id, pick)
	h.respond(c, http.StatusOK, inv, err)
}

func (h *Handler) ListInvoiceReminders(c *gin.Context, id string) {
	list, err := h.svc.Reminders(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	data := make([]geninvoices.Reminder, len(list))
	for i, r := range list {
		data[i] = toReminder(r)
	}
	c.JSON(http.StatusOK, geninvoices.ReminderListResponse{Data: &data})
}

func (h *Handler) SendInvoiceReminder(c *gin.Context, id string) {
	r, err := h.docs.SendReminder(c.Request.Context(), id)
	if err != nil {
		if !dochttp.SendError(c, err) {
			fail(c, err)
		}
		return
	}
	data := toReminder(*r)
	c.JSON(http.StatusCreated, geninvoices.ReminderResponse{Data: &data})
}

func toReminder(r invoices.Reminder) geninvoices.Reminder {
	return geninvoices.Reminder{Id: r.ID, Number: r.Number, SentAt: r.SentAt, Manual: r.Manual}
}

func fail(c *gin.Context, err error) {
	if sendershandler.PickError(c, err) || customfieldshandler.RequiredError(c, err) {
		return
	}
	switch {
	case errors.Is(err, invoices.ErrRecurringNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, invoices.ErrRecurringNeedsCustomer), errors.Is(err, invoices.ErrRecurringNoLines), errors.Is(err, invoices.ErrRecurringLine),
		errors.Is(err, invoices.ErrRecurringFrequency), errors.Is(err, invoices.ErrRecurringStartsToday), errors.Is(err, invoices.ErrRecurringEndsBefore),
		errors.Is(err, invoices.ErrAutoSendNeedsEmail):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, invoices.ErrExternalFileTooLarge):
		middleware.FailErr(c, http.StatusRequestEntityTooLarge, "VALIDATION_ERROR", err)
	case errors.Is(err, invoices.ErrNotFound), errors.Is(err, oms.ErrSalesOrderNotFound), errors.Is(err, customersDomain.ErrCustomerNotFound),
		errors.Is(err, invoices.ErrPaymentNotFound), errors.Is(err, invoices.ErrExternalNoFile), errors.Is(err, invoices.ErrSendNotFound),
		errors.Is(err, oms.ErrSalesOrderRefundNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case reopenRefused(err):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, invoices.ErrNotDraft), errors.Is(err, invoices.ErrOrderAlreadyInvoiced), errors.Is(err, invoices.ErrOrderFullyRefunded),
		errors.Is(err, invoices.ErrNotIssued), errors.Is(err, invoices.ErrPaymentOnCreditNote),
		errors.Is(err, invoices.ErrCreditOfCreditNote), errors.Is(err, invoices.ErrNothingToCredit),
		errors.Is(err, invoices.ErrExternalNumberTaken), errors.Is(err, invoices.ErrExternalPaid), errors.Is(err, invoices.ErrExternalCredited), errors.Is(err, invoices.ErrNumberTaken),
		errors.Is(err, invoices.ErrNotExternal), errors.Is(err, invoices.ErrExternalNotHere), errors.Is(err, invoices.ErrNotOverdue),
		errors.Is(err, invoices.ErrPaidAtCheckout),
		errors.Is(err, oms.ErrRefundCredited), errors.Is(err, oms.ErrRefundInInvoice), errors.Is(err, oms.ErrRefundNoIssuedInvoice),
		errors.Is(err, invoices.ErrSendNotWaiting), errors.Is(err, invoices.ErrSendKeyReused), errors.Is(err, invoices.ErrOrderNotPaid),
		oms.IsPaymentRemovalRefusal(err):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, invoices.ErrNoLines), errors.Is(err, invoices.ErrLineVATMissing),
		errors.Is(err, invoices.ErrLineDescriptionMissing), errors.Is(err, invoices.ErrLineQuantityZero),
		errors.Is(err, invoices.ErrBillToMissing), errors.Is(err, invoices.ErrInvalidPaymentTerm),
		errors.Is(err, invoices.ErrInvalidCurrency), errors.Is(err, invoices.ErrTooManyLines),
		errors.Is(err, invoices.ErrUnknownVATCode), errors.Is(err, ledger.ErrNotRevenue), errors.Is(err, invoices.ErrInvalidLanguage),
		errors.Is(err, invoices.ErrPaymentZero), errors.Is(err, invoices.ErrPaymentInFuture), errors.Is(err, layouts.ErrNotFound), errors.Is(err, layouts.ErrWrongKind),
		errors.Is(err, invoices.ErrCreditNotNegative), errors.Is(err, invoices.ErrCreditExceedsInvoice),
		errors.Is(err, oms.ErrRefundNothingToCredit), errors.Is(err, oms.ErrRefundLineGone),
		errors.Is(err, invoices.ErrExternalNumberMissing), errors.Is(err, invoices.ErrExternalNumberTooLong),
		errors.Is(err, invoices.ErrExternalDueBeforeDate), errors.Is(err, invoices.ErrExternalFileType), errors.Is(err, invoices.ErrNoReminderEmail),
		errors.Is(err, workflows.ErrNotFound), errors.Is(err, paymentmethods.ErrNoAccount), errors.Is(err, paymentmethods.ErrAccountNotBooked),
		errors.Is(err, invoices.ErrOrderPaymentDiffers),
		errors.Is(err, invoices.ErrSendMethod), errors.Is(err, invoices.ErrSendNoRecipient), errors.Is(err, invoices.ErrSendInvalidRecipient),
		errors.Is(err, invoices.ErrSendTooManyRecipients), errors.Is(err, invoices.ErrSendSubject), errors.Is(err, invoices.ErrSendMessageTooLong),
		errors.Is(err, invoices.ErrSendTime), errors.Is(err, invoices.ErrSendKey), errors.Is(err, invoices.ErrBulkEmpty), errors.Is(err, invoices.ErrBulkTooMany),
		errors.Is(err, invoices.ErrBulkNoPDF), errors.Is(err, invoices.ErrPastOrdersRange), errors.Is(err, fx.ErrExchangeRateNotFound), errors.Is(err, fx.ErrInvalidRate):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("invoices: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
}
