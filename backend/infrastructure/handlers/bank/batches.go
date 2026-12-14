package bank

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type batchService interface {
	Payables(ctx context.Context, ids []string) ([]banking.Payee, error)
	CheckBatch(ctx context.Context, in banking.BatchInput) ([]banking.ItemProblem, error)
	CreateBatch(ctx context.Context, in banking.BatchInput) (*banking.PaymentBatch, []banking.ItemProblem, error)
	GetBatch(ctx context.Context, id string) (*banking.PaymentBatch, error)
	ListBatches(ctx context.Context) ([]banking.PaymentBatch, error)
	DeleteBatch(ctx context.Context, id string) error
	ExportBatch(ctx context.Context, id string) (*appbanking.File, error)
	MatchBatch(ctx context.Context, transactionID, batchID string) (*appbanking.Matches, error)
	SendBatchToRevolut(ctx context.Context, id string) (*banking.PaymentBatch, error)
	RevolutPayOptions(ctx context.Context) (appbanking.RevolutPayOptions, error)
}

// maxBatchItems bounds one batch.
const maxBatchItems = 500

func toBatch(b banking.PaymentBatch) genbank.PaymentBatch {
	method := b.Method
	if method == "" {
		method = banking.MethodSEPA
	}
	out := genbank.PaymentBatch{Id: b.ID, AccountId: b.AccountID, Method: genbank.PaymentBatchMethod(method), ExecutionDate: openapi_types.Date{Time: b.ExecutionDate},
		Status: genbank.PaymentBatchStatus(b.Status()), ExportedAt: b.ExportedAt, TotalMinor: b.Total(), OpenMinor: b.OpenMinor(),
		CreatedAt: b.CreatedAt, Items: make([]genbank.PaymentBatchItem, len(b.Items))}
	for i, it := range b.Items {
		out.Items[i] = genbank.PaymentBatchItem{Id: it.ID, DocumentId: it.DocumentID, AmountMinor: it.AmountMinor, PaidMinor: it.PaidMinor,
			CreditorName: it.CreditorName, CreditorIban: it.CreditorIBAN, CreditorBic: it.CreditorBIC,
			Remittance: it.Remittance, CreditorReference: it.CreditorReference}
	}
	return out
}

func batchInput(body genbank.PaymentBatchInput) (banking.BatchInput, bool) {
	if len(body.Items) > maxBatchItems {
		return banking.BatchInput{}, false
	}
	in := banking.BatchInput{AccountID: body.AccountId, ExecutionDate: body.ExecutionDate.Time, Items: make([]banking.BatchItemInput, len(body.Items))}
	if body.Method != nil {
		switch m := banking.BatchMethod(*body.Method); m {
		case banking.MethodSEPA, banking.MethodRevolut:
			in.Method = m
		default:
			return banking.BatchInput{}, false
		}
	}
	for i, it := range body.Items {
		in.Items[i] = banking.BatchItemInput{DocumentID: it.DocumentId}
		if it.AmountMinor != nil {
			in.Items[i].AmountMinor = *it.AmountMinor
		}
	}
	return in, true
}

func code(err error) string {
	var coded *errs.Coded
	if errors.As(err, &coded) {
		return coded.Code()
	}
	return ""
}

func (h *Handler) ListBankPayables(c *gin.Context, p genbank.ListBankPayablesParams) {
	var ids []string
	if p.Ids != nil {
		ids = []string{}
		for _, id := range strings.Split(*p.Ids, ",") {
			if id = strings.TrimSpace(id); id != "" {
				ids = append(ids, id)
			}
		}
		if len(ids) > maxBatchItems {
			badRequest(c, "at most 500 ids")
			return
		}
	}
	list, err := h.batch.Payables(c.Request.Context(), ids)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genbank.BankPayee, len(list))
	for i, p := range list {
		out[i] = genbank.BankPayee{DocumentId: p.DocumentID, Reference: p.Reference, SupplierName: p.SupplierName, Iban: p.IBAN, Bic: p.BIC,
			OpenMinor: p.OpenMinor, Currency: p.Currency, DueDate: date(p.DueDate), InOpenBatch: p.InOpenBatch, OpenBatch: openBatch(p.Batch), Problem: code(p.Problem(p.OpenMinor))}
	}
	c.JSON(http.StatusOK, genbank.BankPayeeListResponse{Data: out})
}

func openBatch(it *banking.OpenBatchItem) *genbank.OpenBatchRef {
	if it == nil {
		return nil
	}
	method := it.Method
	if method == "" {
		method = banking.MethodSEPA
	}
	return &genbank.OpenBatchRef{BatchId: it.BatchID, Method: genbank.PaymentBatchMethod(method),
		ExecutionDate: openapi_types.Date{Time: it.ExecutionDate}, Sent: it.Exported}
}

func (h *Handler) GetRevolutPayOptions(c *gin.Context) {
	o, err := h.batch.RevolutPayOptions(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	ids := o.AccountIDs
	if ids == nil {
		ids = []string{}
	}
	c.JSON(http.StatusOK, genbank.RevolutPayOptionsResponse{Data: genbank.RevolutPayOptions{Offered: o.Offered,
		DefaultAccountId: o.DefaultAccountID, AccountIds: ids}})
}

func (h *Handler) SendPaymentBatchToRevolut(c *gin.Context, id string) {
	b, err := h.batch.SendBatchToRevolut(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genbank.PaymentBatchResponse{Data: toBatch(*b)})
}

func (h *Handler) bindBatch(c *gin.Context) (banking.BatchInput, bool) {
	var body genbank.PaymentBatchInput
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, err.Error())
		return banking.BatchInput{}, false
	}
	in, ok := batchInput(body)
	if !ok {
		badRequest(c, "at most 500 documents in a batch, paid by sepa_file or revolut_draft")
	}
	return in, ok
}

func (h *Handler) CheckPaymentBatch(c *gin.Context) {
	in, ok := h.bindBatch(c)
	if !ok {
		return
	}
	problems, err := h.batch.CheckBatch(c.Request.Context(), in)
	if err != nil {
		fail(c, err)
		return
	}
	out := genbank.PaymentBatchCheck{}
	out.Problems = make([]struct {
		Code       string `json:"code"`
		DocumentId string `json:"document_id"`
		Message    string `json:"message"`
	}, len(problems))
	for i, p := range problems {
		out.Problems[i].DocumentId, out.Problems[i].Code, out.Problems[i].Message = p.DocumentID, code(p.Err), p.Err.Error()
	}
	c.JSON(http.StatusOK, genbank.PaymentBatchCheckResponse{Data: out})
}

func (h *Handler) CreatePaymentBatch(c *gin.Context) {
	in, ok := h.bindBatch(c)
	if !ok {
		return
	}
	b, _, err := h.batch.CreateBatch(c.Request.Context(), in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, genbank.PaymentBatchResponse{Data: toBatch(*b)})
}

func (h *Handler) ListPaymentBatches(c *gin.Context) {
	list, err := h.batch.ListBatches(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genbank.PaymentBatch, len(list))
	for i, b := range list {
		out[i] = toBatch(b)
	}
	c.JSON(http.StatusOK, genbank.PaymentBatchListResponse{Data: out})
}

func (h *Handler) GetPaymentBatch(c *gin.Context, id string) {
	b, err := h.batch.GetBatch(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genbank.PaymentBatchResponse{Data: toBatch(*b)})
}

func (h *Handler) DeletePaymentBatch(c *gin.Context, id string) {
	if err := h.batch.DeleteBatch(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) ExportPaymentBatch(c *gin.Context, id string) {
	f, err := h.batch.ExportBatch(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	c.Data(http.StatusOK, "application/xml", f.Data)
}

func (h *Handler) MatchBankPaymentBatch(c *gin.Context, id string) {
	var body genbank.MatchBankPaymentBatchJSONBody
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.BatchId) == "" {
		badRequest(c, "batch_id is required")
		return
	}
	m, err := h.batch.MatchBatch(c.Request.Context(), id, body.BatchId)
	h.matches(c, m, err)
}

func badRequest(c *gin.Context, message string) {
	middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", message)
}
