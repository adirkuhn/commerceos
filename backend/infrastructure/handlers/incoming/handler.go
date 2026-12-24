// Package incoming serves the incoming documents API (api/incoming).
package incoming

import (
	"github.com/adirkuhn/commerceos/infrastructure/handlers/fxhttp"

	"context"
	"errors"
	appcustomfields "github.com/adirkuhn/commerceos/application/customfields"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genincoming "github.com/adirkuhn/commerceos/api/incoming"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	appparties "github.com/adirkuhn/commerceos/application/parties"
	appsuppliers "github.com/adirkuhn/commerceos/application/suppliers"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/ocr"
	"github.com/adirkuhn/commerceos/domain/parties"
	"github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/thumbnail"
)

type service interface {
	Upload(ctx context.Context, kind incoming.Kind, currency string, uploads []appincoming.Upload) (*incoming.Document, bool, error)
	SuspectedDuplicates(ctx context.Context) ([]incoming.Pair, error)
	Merge(ctx context.Context, keepID, dropID string) (*incoming.Document, error)
	MarkNotDuplicate(ctx context.Context, id, otherID string) error
	Update(ctx context.Context, id string, in appincoming.UpdateInput) (*incoming.Document, error)
	Book(ctx context.Context, id string) (*incoming.Document, error)
	SetExchangeRate(ctx context.Context, id string, micros *int64) (*incoming.Document, error)
	Unbook(ctx context.Context, id string) (*incoming.Document, error)
	Delete(ctx context.Context, id string) error
	IgnoreSender(ctx context.Context, id string) error
	Get(ctx context.Context, id string) (*incoming.Document, error)
	List(ctx context.Context, f incoming.Filter, state incoming.PaymentState) ([]appincoming.Listed, error)
	Duplicates(ctx context.Context, id string) ([]incoming.Duplicate, error)
	RecordPayment(ctx context.Context, id string, in appincoming.PaymentInput) (*incoming.Document, error)
	DeletePayment(ctx context.Context, id, paymentID string) (*incoming.Document, error)
	AddAttachment(ctx context.Context, id string, u appincoming.Upload) (*incoming.Document, error)
	DeleteAttachment(ctx context.Context, id, attachmentID string) (*incoming.Document, error)
	Attachment(ctx context.Context, id, attachmentID string) (*appincoming.File, error)
	Thumbnail(ctx context.Context, id string) (*appincoming.File, error)
	Deliveries(ctx context.Context, id string) ([]incoming.Delivery, error)
	SetDelivery(ctx context.Context, id string, in appincoming.DeliveryInput) (*incoming.Document, error)
	readingService
}

// maxFiles bounds the files of one upload.
const maxFiles = 10

// maxForm bounds one multipart request: its files and a little more.
const maxForm = maxFiles*incoming.MaxFileBytes + 1<<20

type Handler struct {
	svc service
	now func() time.Time
}

func NewHandler(svc service) *Handler { return &Handler{svc: svc, now: time.Now} }

// WithClock sets what "today" is for payment states, for tests.
func (h *Handler) WithClock(now func() time.Time) *Handler {
	h.now = now
	return h
}

// Register mounts the API on rg.
// ocrSvc renders PDF pages for thumbnails.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer, files pms.FileStorage, ocrSvc ocr.Service) {
	repo, supplierRepo := repositories.NewIncomingDocumentRepo(db), repositories.NewSupplierRepo(db)
	svc := appincoming.NewService(db, repo, repositories.NewVATCodeRepo(db),
		repositories.NewTenantSettingsRepo(db), files, outbox).
		WithReading(repo, repo, supplierRepo, appsuppliers.NewCreateSupplierUseCase(db, supplierRepo, outbox)).
		WithSupplierMatching(appparties.Finder{Kind: parties.Supplier, Store: repositories.NewPartyRepo(db)}).
		WithDeliveries(repositories.NewIncomingDeliveryRepo(db)).
		WithCustomFields(appcustomfields.NewRequired(repositories.NewCustomFieldRepo(db))).
		WithRates(repositories.NewExchangeRateRepo(db)).
		WithThumbnails(repo, thumbnail.New(ocrSvc)).
		WithDedupe(Dedupe(db, repo)).
		WithIgnoredSenders(repositories.NewIncomingMailFilterRepo(db))
	genincoming.RegisterHandlers(rg, NewHandler(svc))
}

// PaymentService builds the incoming use case for what records and
// deletes a document's payments elsewhere (banking's matching), so the
// document's rules and events stay the incoming use case's.
func PaymentService(db *gorm.DB, outbox eventrecord.Enqueuer) *appincoming.Service {
	return appincoming.NewService(db, repositories.NewIncomingDocumentRepo(db), repositories.NewVATCodeRepo(db),
		repositories.NewTenantSettingsRepo(db), nil, outbox)
}

func (h *Handler) ListIncomingDocuments(c *gin.Context, p genincoming.ListIncomingDocumentsParams) {
	f := incoming.Filter{SupplierID: deref(p.SupplierId), Query: deref(p.Q)}
	if p.Kind != nil {
		f.Kind = incoming.Kind(*p.Kind)
	}
	if p.Status != nil {
		f.Status = incoming.Status(*p.Status)
	}
	if p.From != nil {
		t := p.From.Time
		f.From = &t
	}
	if p.To != nil {
		t := p.To.Time
		f.To = &t
	}
	state := incoming.StateNone
	if p.State != nil {
		state = incoming.PaymentState(*p.State)
	}
	list, err := h.svc.List(c.Request.Context(), f, state)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genincoming.IncomingDocument, 0, len(list))
	for _, l := range list {
		d := h.toGen(l.Document)
		d.PossibleDuplicate = l.PossibleDuplicate
		out = append(out, d)
	}
	c.JSON(http.StatusOK, genincoming.IncomingDocumentListResponse{Data: out})
}

func (h *Handler) CreateIncomingDocument(c *gin.Context) {
	if !readForm(c) {
		return
	}
	kind := incoming.Kind(c.Request.FormValue("kind"))
	var uploads []appincoming.Upload
	if c.Request.MultipartForm != nil {
		headers := c.Request.MultipartForm.File["file"]
		if len(headers) > maxFiles {
			middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "send at most 10 files at once")
			return
		}
		for _, fh := range headers {
			u, ok := readFile(c, fh)
			if !ok {
				return
			}
			uploads = append(uploads, u)
		}
	}
	d, already, err := h.svc.Upload(c.Request.Context(), kind, c.Request.FormValue("currency"), uploads)
	if err != nil {
		fail(c, err)
		return
	}
	out := h.toGen(*d)
	if err := h.withReading(c.Request.Context(), &out); err != nil {
		fail(c, err)
		return
	}
	status := http.StatusCreated
	if already {
		status = http.StatusOK
	}
	c.JSON(status, genincoming.IncomingUploadResponse{Data: out, AlreadyStored: already})
}

func (h *Handler) AddIncomingAttachment(c *gin.Context, id string) {
	if !readForm(c) {
		return
	}
	if c.Request.MultipartForm == nil || len(c.Request.MultipartForm.File["file"]) != 1 {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "send one file")
		return
	}
	u, ok := readFile(c, c.Request.MultipartForm.File["file"][0])
	if !ok {
		return
	}
	d, err := h.svc.AddAttachment(c.Request.Context(), id, u)
	h.answer(c, http.StatusCreated, d, err)
}

// readForm parses the multipart form; it answers the request itself when
// the form is too large or unusable.
func readForm(c *gin.Context) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxForm)
	if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			middleware.FailErr(c, http.StatusRequestEntityTooLarge, "VALIDATION_ERROR", incoming.ErrFileTooLarge)
		} else {
			middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		}
		return false
	}
	return true
}

func readFile(c *gin.Context, fh *multipart.FileHeader) (appincoming.Upload, bool) {
	if fh.Size > incoming.MaxFileBytes {
		middleware.FailErr(c, http.StatusRequestEntityTooLarge, "VALIDATION_ERROR", incoming.ErrFileTooLarge)
		return appincoming.Upload{}, false
	}
	f, err := fh.Open()
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return appincoming.Upload{}, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, incoming.MaxFileBytes+1))
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return appincoming.Upload{}, false
	}
	return appincoming.Upload{Name: fh.Filename, Data: data}, true
}

func (h *Handler) BulkIncomingDocuments(c *gin.Context, action string) {
	var req genincoming.BulkInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	ctx := c.Request.Context()
	out := make([]genincoming.BulkOutcome, 0, len(req.Ids))
	for _, id := range req.Ids {
		var err error
		switch action {
		case "delete":
			err = h.svc.Delete(ctx, id)
		case "book":
			_, err = h.svc.Book(ctx, id)
		default:
			middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "the action is delete or book")
			return
		}
		o := genincoming.BulkOutcome{Id: id, Ok: err == nil}
		if err != nil {
			code := errorCode(err)
			o.ErrorCode = &code
		}
		out = append(out, o)
	}
	c.JSON(http.StatusOK, genincoming.BulkResponse{Data: out})
}

func (h *Handler) GetIncomingDocument(c *gin.Context, id string) {
	d, err := h.svc.Get(c.Request.Context(), id)
	h.answer(c, http.StatusOK, d, err)
}

func (h *Handler) UpdateIncomingDocument(c *gin.Context, id string) {
	var req genincoming.IncomingDocumentInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := appincoming.UpdateInput{
		SupplierID: req.SupplierId, Reference: deref(req.Reference), CorrectsReference: deref(req.CorrectsReference), Currency: req.Currency,
		PricesIncludeTax: req.PricesIncludeTax != nil && *req.PricesIncludeTax, Notes: deref(req.Notes),
		DocumentDate: dateIn(req.DocumentDate), DueDate: dateIn(req.DueDate),
	}
	if req.Kind != nil {
		in.Kind = incoming.Kind(*req.Kind)
	}
	for _, l := range req.Lines {
		line := appincoming.LineInput{
			Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor,
			VATCodeID: l.VatCodeId, LedgerAccountID: l.LedgerAccountId,
		}
		if l.UnitPrice != nil {
			exact, err := incoming.ParseUnitPrice(*l.UnitPrice)
			if err != nil {
				fail(c, err)
				return
			}
			line.UnitPriceE4 = &exact
		}
		in.Lines = append(in.Lines, line)
	}
	d, err := h.svc.Update(c.Request.Context(), id, in)
	h.answer(c, http.StatusOK, d, err)
}

func (h *Handler) DeleteIncomingDocument(c *gin.Context, id string) {
	if err := h.svc.Delete(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// SetIncomingDocumentExchangeRate types in the rate a draft in another
// currency is booked at.
func (h *Handler) SetIncomingDocumentExchangeRate(c *gin.Context, id string) {
	var req genincoming.SetIncomingDocumentExchangeRateJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	micros, err := fxhttp.ParseRate(req.ExchangeRate)
	if err != nil {
		fail(c, err)
		return
	}
	d, err := h.svc.SetExchangeRate(c.Request.Context(), id, micros)
	h.answer(c, http.StatusOK, d, err)
}

func (h *Handler) BookIncomingDocument(c *gin.Context, id string) {
	d, err := h.svc.Book(c.Request.Context(), id)
	h.answer(c, http.StatusOK, d, err)
}

func (h *Handler) ReopenIncomingDocument(c *gin.Context, id string) {
	d, err := h.svc.Unbook(c.Request.Context(), id)
	h.answer(c, http.StatusOK, d, err)
}

func (h *Handler) ListIncomingDeliveries(c *gin.Context, id string) {
	list, err := h.svc.Deliveries(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genincoming.Delivery, len(list))
	for i, d := range list {
		ids := d.InvoiceIDs
		if ids == nil {
			ids = []string{}
		}
		out[i] = genincoming.Delivery{Id: d.ID, ArrivedAt: d.ArrivedAt, Quantity: d.Quantity, ValueMinor: d.Value, InvoiceIds: ids}
	}
	c.JSON(http.StatusOK, genincoming.DeliveryListResponse{Data: out})
}

func (h *Handler) SetIncomingDelivery(c *gin.Context, id string) {
	var req genincoming.DeliveryInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	d, err := h.svc.SetDelivery(c.Request.Context(), id, appincoming.DeliveryInput{DeliveryID: req.DeliveryId})
	h.answer(c, http.StatusOK, d, err)
}

func (h *Handler) ListIncomingDuplicates(c *gin.Context, id string) {
	list, err := h.svc.Duplicates(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genincoming.Duplicate, 0, len(list))
	for _, d := range list {
		reasons := make([]genincoming.DuplicateReason, len(d.Reasons))
		for i, r := range d.Reasons {
			reasons[i] = genincoming.DuplicateReason(r)
		}
		out = append(out, genincoming.Duplicate{
			Id: d.Document.ID, Kind: genincoming.Kind(d.Document.Kind), Status: genincoming.Status(d.Document.Status),
			Reference: d.Document.Reference, SupplierName: d.Document.SupplierName, DocumentDate: dateOut(d.Document.DocumentDate),
			Currency: d.Document.Currency, GrossMinor: d.Document.Totals().Gross, Reasons: reasons,
		})
	}
	c.JSON(http.StatusOK, genincoming.DuplicateListResponse{Data: out})
}

func (h *Handler) RecordIncomingPayment(c *gin.Context, id string) {
	var req genincoming.PaymentInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	d, err := h.svc.RecordPayment(c.Request.Context(), id, appincoming.PaymentInput{PaidOn: req.PaidOn.Time, AmountMinor: req.AmountMinor, Note: deref(req.Note)})
	h.answer(c, http.StatusCreated, d, err)
}

func (h *Handler) DeleteIncomingPayment(c *gin.Context, id, paymentID string) {
	d, err := h.svc.DeletePayment(c.Request.Context(), id, paymentID)
	h.answer(c, http.StatusOK, d, err)
}

func (h *Handler) DeleteIncomingAttachment(c *gin.Context, id, attachmentID string) {
	d, err := h.svc.DeleteAttachment(c.Request.Context(), id, attachmentID)
	h.answer(c, http.StatusOK, d, err)
}

// IgnoreIncomingSender ignores a mailed draft's sender and deletes it.
func (h *Handler) IgnoreIncomingSender(c *gin.Context, id string) {
	if err := h.svc.IgnoreSender(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// GetIncomingAttachment sends a file inline for the preview, with the
// shown types only; anything else downloads.
func (h *Handler) GetIncomingAttachment(c *gin.Context, id, attachmentID string) {
	f, err := h.svc.Attachment(c.Request.Context(), id, attachmentID)
	if err != nil {
		fail(c, err)
		return
	}
	kind, disposition := "application/octet-stream", "attachment"
	switch f.ContentType {
	case "application/pdf", "image/png", "image/jpeg":
		kind, disposition = f.ContentType, "inline"
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox")
	c.Header("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": f.Name}))
	c.Data(http.StatusOK, kind, f.Data)
}

// thumbnailMaxAge is how long a browser may reuse a thumbnail: a minute,
// as long as a hover card keeps it (entities/entityCache), since a draft's
// first file can be removed or another added.
const thumbnailMaxAge = "private, max-age=60"

// GetIncomingThumbnail sends the small picture of a document's file.
func (h *Handler) GetIncomingThumbnail(c *gin.Context, id string) {
	f, err := h.svc.Thumbnail(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", thumbnailMaxAge)
	c.Data(http.StatusOK, f.ContentType, f.Data)
}

func (h *Handler) answer(c *gin.Context, status int, d *incoming.Document, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	out := h.toGen(*d)
	if err := h.withReading(c.Request.Context(), &out); err != nil {
		fail(c, err)
		return
	}
	c.JSON(status, genincoming.IncomingDocumentResponse{Data: out})
}

func (h *Handler) toGen(d incoming.Document) genincoming.IncomingDocument {
	tot := d.Totals()
	s := d.Settlement(h.now().UTC())
	out := genincoming.IncomingDocument{
		Id: d.ID, Kind: genincoming.Kind(d.Kind), Status: genincoming.Status(d.Status), SupplierId: d.SupplierID,
		Reference: d.Reference, CorrectsReference: d.CorrectsReference, DocumentDate: dateOut(d.DocumentDate), DueDate: dateOut(d.DueDate), Currency: d.Currency,
		ExchangeRate: fxhttp.Rate(d.FXRateMicros), GrossInShopCurrency: fxhttp.InShopCurrency(tot.Gross, d.FXRateMicros),
		PricesIncludeTax: d.PricesIncludeTax, Notes: d.Notes, PurchaseOrderId: d.PurchaseOrderID, DeliveryId: d.DeliveryID,
		Lines: make([]genincoming.Line, 0, len(d.Lines)), Payments: make([]genincoming.Payment, 0, len(d.Payments)),
		Attachments: make([]genincoming.Attachment, 0, len(d.Attachments)),
		Totals:      totalsOut(tot),
		Settlement:  genincoming.Settlement{PaidMinor: s.Paid, BalanceMinor: s.Balance},
		CreatedAt:   d.CreatedAt, UpdatedAt: d.UpdatedAt,
	}
	if d.SupplierName != "" {
		name := d.SupplierName
		out.SupplierName = &name
	}
	if d.Email != nil {
		out.Email = &genincoming.ReceivedEmail{From: d.Email.From, Subject: d.Email.Subject, ReceivedAt: d.Email.ReceivedAt}
	}
	if s.State != incoming.StateNone {
		st := genincoming.PaymentState(s.State)
		out.Settlement.State = &st
	}
	for _, l := range d.Lines {
		out.Lines = append(out.Lines, genincoming.Line{
			Id: l.ID, Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, UnitPrice: l.UnitPrice(),
			VatCodeId: l.VATCodeID, VatRateBasisPoints: l.VATRateBasisPoints, LedgerAccountId: l.LedgerAccountID, AmountMinor: l.Amount(),
		})
	}
	for _, p := range d.Payments {
		out.Payments = append(out.Payments, genincoming.Payment{Id: p.ID, PaidOn: openapi_types.Date{Time: p.PaidOn}, AmountMinor: p.AmountMinor, Note: p.Note,
			BankTransactionId: p.BankTransactionID, BankLink: genincoming.PaymentBankLink(p.BankLink)})
	}
	for _, a := range d.Attachments {
		out.Attachments = append(out.Attachments, genincoming.Attachment{
			Id: a.ID, FileName: a.FileName, ContentType: incoming.BaseType(a.ContentType), SizeBytes: a.SizeBytes,
			FromPurchaseOrder: a.FromReceiving, CreatedAt: a.CreatedAt,
		})
	}
	return out
}

func totalsOut(tot incoming.Totals) genincoming.Totals {
	out := genincoming.Totals{NetMinor: tot.Net, VatMinor: tot.VAT, SelfAssessedVatMinor: tot.SelfAssessedVAT, GrossMinor: tot.Gross, ByRate: make([]genincoming.RateTotal, 0, len(tot.ByRate))}
	for _, r := range tot.ByRate {
		rt := genincoming.RateTotal{RateBasisPoints: r.RateBasisPoints, NetMinor: r.Net, VatMinor: r.VAT}
		if r.SelfAssessed {
			self := true
			rt.SelfAssessed = &self
		}
		out.ByRate = append(out.ByRate, rt)
	}
	return out
}

func dateOut(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	return &openapi_types.Date{Time: *t}
}

func dateIn(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	t := d.Time
	return &t
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
