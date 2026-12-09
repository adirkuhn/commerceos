// Package quotes wires the saved quotes API (api/quotes) to its use cases.
package quotes

import (
	"context"
	"errors"
	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	appcustomfields "github.com/adirkuhn/commerceos/application/customfields"
	customfieldshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customfields"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genquotes "github.com/adirkuhn/commerceos/api/quotes"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	appinventory "github.com/adirkuhn/commerceos/application/inventory"
	"github.com/adirkuhn/commerceos/application/quotebulk"
	appquotes "github.com/adirkuhn/commerceos/application/quotes"
	appsenders "github.com/adirkuhn/commerceos/application/senders"
	"github.com/adirkuhn/commerceos/domain/bulk"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/domain/ledger"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/outbox"
	"github.com/adirkuhn/commerceos/domain/quotes"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
	omshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/oms"
	pmshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/pms"
	sendershandler "github.com/adirkuhn/commerceos/infrastructure/handlers/senders"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type createUC interface {
	Execute(ctx context.Context, in quotes.Input) (*quotes.Quote, error)
}

type updateUC interface {
	Execute(ctx context.Context, id string, in quotes.Input) (*quotes.Quote, error)
}

type getUC interface {
	Execute(ctx context.Context, id string) (*quotes.Quote, error)
}

type listUC interface {
	Execute(ctx context.Context, in appquotes.ListQuotesInput) (*appquotes.ListQuotesResult, error)
}

type deleteUC interface {
	Execute(ctx context.Context, id string) error
}

type checkStockUC interface {
	Execute(ctx context.Context, quoteID, warehouseID string) (*appquotes.StockCheck, error)
}

type senderUC interface {
	Execute(ctx context.Context, id string, identityID *string) (*quotes.Quote, error)
}

type convertUC interface {
	Execute(ctx context.Context, in appquotes.ConvertQuoteInput) (*appquotes.ConvertQuoteResult, error)
}

type UseCases struct {
	Create     createUC
	Update     updateUC
	Get        getUC
	List       listUC
	Delete     deleteUC
	CheckStock checkStockUC
	Convert    convertUC
	Finalise   getUC
	// Sender picks the sender identity a draft goes out as.
	Sender senderUC
	// Documents prints and sends quotes (application/documents).
	Documents documentsUC
	Bulk      bulkUC
}

type documentsUC interface {
	QuotePDF(ctx context.Context, id string) (*appdocuments.File, error)
	DocumentEmail(ctx context.Context, kind appdocuments.SendKind, id string) (*appdocuments.DocumentEmail, error)
	SendDocument(ctx context.Context, kind appdocuments.SendKind, id string, in docsend.Request) (*docsend.Send, error)
	DocumentSends(ctx context.Context, kind appdocuments.SendKind, id string) ([]docsend.Send, error)
	CancelDocumentSend(ctx context.Context, kind appdocuments.SendKind, id, sendID string) (*docsend.Send, error)
	QuoteOnlineEmail(ctx context.Context, id string) (*appdocuments.DocumentEmail, error)
	QuoteAnswering(ctx context.Context, id string) (*appdocuments.QuoteAnswering, error)
	SignQuoteAsShop(ctx context.Context, id, name, signature string) (*appdocuments.QuoteAnswering, error)
	PreviewQuote(ctx context.Context, id string) (*appdocuments.PublicQuote, error)
}

// bulkUC runs one action over many quotes (application/quotebulk).
type bulkUC interface {
	Send(ctx context.Context, ids []string, finaliseDrafts bool, key string) ([]bulk.Outcome, error)
	MarkSent(ctx context.Context, ids []string, finaliseDrafts bool, key string) ([]bulk.Outcome, error)
	Finalise(ctx context.Context, ids []string) ([]bulk.Outcome, error)
	Delete(ctx context.Context, ids []string) ([]bulk.Outcome, error)
	PDFs(ctx context.Context, ids []string) (*appdocuments.File, []bulk.Outcome, error)
}

type Handler struct{ uc UseCases }

func NewHandler(uc UseCases) *Handler { return &Handler{uc: uc} }

var _ genquotes.ServerInterface = (*Handler)(nil)

// Register wires the use cases on the real adapters. No RequireRole: every
// authenticated role may work quotes (owner's call, 2026-10-23).
func Register(rg gin.IRouter, db *gorm.DB, outboxRepo outbox.Repository, docs documentsUC) {
	repo := repositories.NewQuoteRepo(db)
	get, del := appquotes.NewGetQuoteUseCase(db, repo), appquotes.NewDeleteQuoteUseCase(db, repo, outboxRepo)
	customers, _ := customerReaders(db, outboxRepo)
	identities := repositories.NewSenderIdentityRepo(db)
	finalise := appquotes.NewFinaliseQuoteUseCase(db, repo, outboxRepo).
		WithSenders(appsenders.NewDefaults(repositories.NewCustomerRepo(db), repositories.NewWorkflowRepo(db))).
		WithCustomFields(appcustomfields.NewRequired(repositories.NewCustomFieldRepo(db)))
	genquotes.RegisterHandlers(rg, NewHandler(UseCases{
		Create:    appquotes.NewCreateQuoteUseCase(db, repo, customers, outboxRepo),
		Update:    appquotes.NewUpdateQuoteUseCase(db, repo, customers, outboxRepo),
		Get:       get,
		List:      appquotes.NewListQuotesUseCase(db, repo),
		Delete:    del,
		Finalise:  finalise,
		Sender:    appquotes.NewSetQuoteSenderUseCase(db, repo, outboxRepo, appsenders.NewChecker(identities)),
		Documents: docs,
		Bulk:      quotebulk.New(get, finalise, del, docs),
		CheckStock: appquotes.NewCheckQuoteStockUseCase(db, repo,
			appinventory.NewAllocateSaleStockUseCase(db, repositories.NewStockMovementRepo(db), repositories.NewBatchRepo(db), outboxRepo)),
		Convert: NewConvertUseCase(db, outboxRepo),
	}))
}

func customerReaders(db *gorm.DB, outboxRepo outbox.Repository) (*appcustomers.GetCustomerUseCase, *appcustomers.ListShippingAddressesUseCase) {
	customerRepo := repositories.NewCustomerRepo(db)
	return appcustomers.NewGetCustomerUseCase(db, customerRepo), appcustomers.NewListShippingAddressesUseCase(appcustomers.ShippingAddressDeps{
		DB: db, Customers: customerRepo, Addresses: repositories.NewCustomerShippingAddressRepo(db), Outbox: outboxRepo,
	})
}

// NewConvertUseCase makes sales orders of quotes, on the real adapters.
func NewConvertUseCase(db *gorm.DB, outboxRepo outbox.Repository) *appquotes.ConvertQuoteToSalesOrderUseCase {
	customers, shippingAddresses := customerReaders(db, outboxRepo)
	return appquotes.NewConvertQuoteToSalesOrderUseCase(db, appquotes.ConvertQuoteDeps{
		Quotes: repositories.NewQuoteRepo(db), Catalog: pmshandler.NewListPriceListUseCase(db), Customers: customers, ShippingAddresses: shippingAddresses,
		Orders: omshandler.NewCreateSalesOrderUseCase(db, outboxRepo), Outbox: outboxRepo, Now: time.Now,
		VATCodes: appbookkeeping.NewListVATCodesUseCase(db, repositories.NewVATCodeRepo(db)),
	})
}

func (h *Handler) ListQuotes(c *gin.Context, params genquotes.ListQuotesParams) {
	in := appquotes.ListQuotesInput{}
	if params.Page != nil {
		in.Page = *params.Page
	}
	if params.PerPage != nil {
		in.PerPage = *params.PerPage
	}
	if params.Search != nil {
		in.Search = *params.Search
	}
	in.Drafts = params.Drafts
	if params.Status != nil {
		st := quotes.Status(*params.Status)
		in.Status = &st
	}
	result, err := h.uc.List.Execute(c.Request.Context(), in)
	if err := mapError(c, err); err != nil {
		return
	}
	data := make([]genquotes.QuoteSummary, len(result.Quotes))
	for i, s := range result.Quotes {
		data[i] = toGenSummary(s)
	}
	c.JSON(http.StatusOK, genquotes.QuoteListResponse{Data: &data, Meta: &struct {
		Total int64 `json:"total"`
	}{Total: result.Total}})
}

func (h *Handler) CreateQuote(c *gin.Context) {
	in, ok := bindInput(c)
	if !ok {
		return
	}
	q, err := h.uc.Create.Execute(c.Request.Context(), in)
	if err := mapError(c, err); err != nil {
		return
	}
	data := toGenQuote(q)
	c.JSON(http.StatusCreated, genquotes.QuoteResponse{Data: &data})
}

func (h *Handler) FinaliseQuote(c *gin.Context, id genquotes.Id) {
	q, err := h.uc.Finalise.Execute(c.Request.Context(), id.String())
	if err := mapError(c, err); err != nil {
		return
	}
	data := toGenQuote(q)
	c.JSON(http.StatusOK, genquotes.QuoteResponse{Data: &data})
}

// SetQuoteSenderIdentity picks the sender identity a draft quote goes
// out as; null follows its workflow's.
func (h *Handler) SetQuoteSenderIdentity(c *gin.Context, id genquotes.Id) {
	var req genquotes.SetQuoteSenderIdentityJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	var pick *string
	if req.SenderIdentityId != nil {
		v := req.SenderIdentityId.String()
		pick = &v
	}
	q, err := h.uc.Sender.Execute(c.Request.Context(), id.String(), pick)
	if err := mapError(c, err); err != nil {
		return
	}
	data := toGenQuote(q)
	c.JSON(http.StatusOK, genquotes.QuoteResponse{Data: &data})
}

func (h *Handler) GetQuotePdf(c *gin.Context, id genquotes.Id) {
	f, err := h.uc.Documents.QuotePDF(c.Request.Context(), id.String())
	if err := mapError(c, err); err != nil {
		return
	}
	dochttp.WritePDF(c, f)
}

func (h *Handler) GetQuote(c *gin.Context, id genquotes.Id) {
	q, err := h.uc.Get.Execute(c.Request.Context(), id.String())
	if err := mapError(c, err); err != nil {
		return
	}
	data := toGenQuote(q)
	c.JSON(http.StatusOK, genquotes.QuoteResponse{Data: &data})
}

func (h *Handler) UpdateQuote(c *gin.Context, id genquotes.Id) {
	in, ok := bindInput(c)
	if !ok {
		return
	}
	q, err := h.uc.Update.Execute(c.Request.Context(), id.String(), in)
	if err := mapError(c, err); err != nil {
		return
	}
	data := toGenQuote(q)
	c.JSON(http.StatusOK, genquotes.QuoteResponse{Data: &data})
}

func (h *Handler) DeleteQuote(c *gin.Context, id genquotes.Id) {
	if err := mapError(c, h.uc.Delete.Execute(c.Request.Context(), id.String())); err != nil {
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) CheckQuoteStock(c *gin.Context, id genquotes.Id, params genquotes.CheckQuoteStockParams) {
	check, err := h.uc.CheckStock.Execute(c.Request.Context(), id.String(), params.WarehouseId.String())
	if err := mapError(c, err); err != nil {
		return
	}
	lines := make([]genquotes.QuoteStockCheckLine, len(check.Lines))
	for i, l := range check.Lines {
		lines[i] = genquotes.QuoteStockCheckLine{ProductId: l.ProductID, SkuId: l.SKUID, Quantity: l.Quantity, Available: l.Available, Short: l.Short}
	}
	resp := genquotes.QuoteStockCheckResponse{}
	resp.Data = &struct {
		HasShortfall bool                            `json:"has_shortfall"`
		Lines        []genquotes.QuoteStockCheckLine `json:"lines"`
	}{HasShortfall: check.HasShortfall(), Lines: lines}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) ConvertQuoteToSalesOrder(c *gin.Context, id genquotes.Id) {
	var req genquotes.ConvertQuoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := appquotes.ConvertQuoteInput{QuoteID: id.String(), WarehouseID: req.WarehouseId.String()}
	if req.Number != nil {
		in.Number = *req.Number
	}
	if req.ShippingAddressId != nil {
		in.ShippingAddressID = req.ShippingAddressId.String()
	}
	result, err := h.uc.Convert.Execute(c.Request.Context(), in)
	if err := mapError(c, err); err != nil {
		return
	}
	resp := genquotes.ConvertQuoteResponse{}
	resp.Data = &struct {
		NeedsStockReview bool   `json:"needs_stock_review"`
		Number           string `json:"number"`
		SalesOrderId     string `json:"sales_order_id"`
	}{NeedsStockReview: result.NeedsStockReview, Number: result.Number, SalesOrderId: result.SalesOrderID}
	c.JSON(http.StatusCreated, resp)
}

func bindInput(c *gin.Context) (quotes.Input, bool) {
	var req genquotes.QuoteInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return quotes.Input{}, false
	}
	in := quotes.Input{DiscountBasisPoints: req.DiscountBasisPoints, PricesIncludeTax: req.PricesIncludeTax, Lines: make([]quotes.Line, len(req.Lines))}
	if req.ReferenceText != nil {
		in.ReferenceText = *req.ReferenceText
	}
	if req.QuoteDate != nil {
		d := req.QuoteDate.Time
		in.QuoteDate = &d
	}
	if req.ValidUntil != nil {
		d := req.ValidUntil.Time
		in.ValidUntil = &d
	}
	if req.CurrencyCode != nil {
		in.CurrencyCode = *req.CurrencyCode
	}
	if req.LayoutId != nil {
		id := req.LayoutId.String()
		in.LayoutID = &id
	}
	if req.CustomerId != nil {
		id := req.CustomerId.String()
		in.CustomerID = &id
	}
	for i, l := range req.Lines {
		line := quotes.Line{Quantity: l.Quantity, UnitPriceMinorUnits: l.UnitPriceMinorUnits}
		if l.ProductId != nil {
			line.ProductID = l.ProductId.String()
		}
		if l.SkuId != nil {
			line.SKUID = l.SkuId.String()
		}
		if l.Description != nil {
			line.Description = *l.Description
		}
		if l.VatCodeId != nil {
			id := l.VatCodeId.String()
			line.VATCodeID = &id
		}
		if l.LedgerAccountId != nil {
			id := l.LedgerAccountId.String()
			line.LedgerAccountID = &id
		}
		in.Lines[i] = line
	}
	return in, true
}

func toGenSummary(s quotes.Summary) genquotes.QuoteSummary {
	return genquotes.QuoteSummary{
		Id: s.ID, Number: genNumber(s.Number), Reference: genReference(s.Number), ReferenceText: s.ReferenceText,
		QuoteDate: openapi_types.Date{Time: s.QuoteDate}, ValidUntil: genDate(s.ValidUntil), Customer: toGenCustomer(s.Customer),
		CurrencyCode:        s.CurrencyCode,
		DiscountBasisPoints: s.DiscountBasisPoints, LineCount: s.LineCount, TotalMinorUnits: s.TotalMinorUnits,
		SentAt: s.SentAt, Status: genquotes.QuoteStatus(s.Status(time.Now())), CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
}

func toGenQuote(q *quotes.Quote) genquotes.Quote {
	lines := make([]genquotes.QuoteLine, len(q.Lines))
	for i, l := range q.Lines {
		lines[i] = genquotes.QuoteLine{
			ProductId: l.ProductID, SkuId: l.SKUID, Description: l.Description, VatCodeId: l.VATCodeID, LedgerAccountId: l.LedgerAccountID, Quantity: l.Quantity,
			UnitPriceMinorUnits: l.UnitPriceMinorUnits, LineTotalMinorUnits: l.Quantity * l.UnitPriceMinorUnits,
		}
	}
	return genquotes.Quote{
		Id: q.ID, Number: genNumber(q.Number), Reference: genReference(q.Number), ReferenceText: q.ReferenceText,
		QuoteDate: openapi_types.Date{Time: q.QuoteDate}, ValidUntil: genDate(q.ValidUntil), PricesIncludeTax: q.PricesIncludeTax,
		Customer:            toGenCustomer(q.Customer),
		CurrencyCode:        q.CurrencyCode,
		DiscountBasisPoints: q.DiscountBasisPoints, LineCount: len(q.Lines), TotalMinorUnits: q.Total(),
		SentAt: q.SentAt, Status: genquotes.QuoteStatus(q.Status(time.Now())), CreatedAt: q.CreatedAt, UpdatedAt: q.UpdatedAt, Lines: lines, LayoutId: q.LayoutID, SenderIdentityId: q.SenderIdentityID,
	}
}

// genNumber and genReference are null for a draft.
func genNumber(n int64) *int64 {
	if n == 0 {
		return nil
	}
	return &n
}

func genReference(n int64) *string {
	if n == 0 {
		return nil
	}
	r := quotes.Reference(n)
	return &r
}

func genDate(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	return &openapi_types.Date{Time: *t}
}

func toGenCustomer(c *quotes.CustomerRef) *genquotes.QuoteCustomer {
	if c == nil {
		return nil
	}
	return &genquotes.QuoteCustomer{Id: c.ID, Name: c.Name, Email: c.Email}
}

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	if sendershandler.PickError(c, err) || customfieldshandler.RequiredError(c, err) {
		return err
	}
	switch {
	case errors.Is(err, quotes.ErrQuoteNotFound), errors.Is(err, customersDomain.ErrShippingAddressNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, customersDomain.ErrCustomerNotFound):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, quotes.ErrReferenceTooLong), errors.Is(err, quotes.ErrExpiresBeforeDate),
		errors.Is(err, quotes.ErrFreeLineNeedsDescription), errors.Is(err, quotes.ErrFreeLineNeedsVAT),
		errors.Is(err, quotes.ErrInvalidDiscount), errors.Is(err, quotes.ErrInvalidCurrency),
		errors.Is(err, quotes.ErrInvalidLine), errors.Is(err, quotes.ErrDuplicateLine), errors.Is(err, quotes.ErrTooManyLines),
		errors.Is(err, quotes.ErrLineUnavailable), errors.Is(err, quotes.ErrNothingToOrder),
		errors.Is(err, quotes.ErrAlreadyFinal), errors.Is(err, quotes.ErrEmptyQuote), errors.Is(err, quotes.ErrQuoteIsDraft),
		errors.Is(err, layouts.ErrNotFound), errors.Is(err, layouts.ErrWrongKind), errors.Is(err, omsDomain.ErrEmptyLineItems),
		errors.Is(err, ledger.ErrNotRevenue), errors.Is(err, bulk.ErrEmpty), errors.Is(err, bulk.ErrTooMany), errors.Is(err, bulk.ErrNoPDF),
		errors.Is(err, quotes.ErrQuoteAnswered), errors.Is(err, quotes.ErrSigningOff), errors.Is(err, quotes.ErrShopSignsFirst),
		errors.Is(err, quotes.ErrSignerName), errors.Is(err, quotes.ErrSignerEmail), errors.Is(err, quotes.ErrSignature),
		errors.Is(err, quotes.ErrRejectReason):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("quotes: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}
