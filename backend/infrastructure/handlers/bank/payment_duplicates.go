package bank

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	apppaydedupe "github.com/adirkuhn/commerceos/application/paydedupe"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// paymentDedupe lists and removes payments recorded twice
// (application/paydedupe).
type paymentDedupe interface {
	Suspected(ctx context.Context) ([]apppaydedupe.Pair, error)
	ForDocument(ctx context.Context, kind paydedupe.Kind, id string) ([]apppaydedupe.Pair, error)
	Merge(ctx context.Context, kind paydedupe.Kind, documentID, keepID, dropID string) error
}

// PaymentDedupe is the production wiring of payment dedupe.
func PaymentDedupe(db *gorm.DB, outbox eventrecord.Enqueuer) *apppaydedupe.Service {
	return apppaydedupe.NewService(apppaydedupe.Deps{DB: db, Store: repositories.NewPaymentDedupeRepo(db),
		Invoices: repositories.NewInvoiceRepo(db), Incoming: repositories.NewIncomingDocumentRepo(db),
		Locks: repositories.NewPeriodsRepo(db), Outbox: outbox})
}

// WithPaymentDedupe serves the payments recorded twice.
func (h *Handler) WithPaymentDedupe(d paymentDedupe) *Handler {
	h.payments = d
	return h
}

var (
	paymentMergeConflict = []error{paydedupe.ErrMergeKeepBank, paydedupe.ErrMergeBothBank, paydedupe.ErrMergeNotOverpaid,
		paydedupe.ErrMergeLocked}
	paymentMergeInvalid = []error{paydedupe.ErrMergeAmounts, paydedupe.ErrMergeDates, paydedupe.ErrMergeDocuments,
		paydedupe.ErrMergeSame}
)

func kindOf(k genbank.BankPaymentDuplicateKind) (paydedupe.Kind, bool) {
	switch k {
	case genbank.BankPaymentDuplicateKindInvoice:
		return paydedupe.OnInvoice, true
	case genbank.BankPaymentDuplicateKindIncoming:
		return paydedupe.OnIncoming, true
	}
	return "", false
}

func (h *Handler) ListPaymentDuplicates(c *gin.Context, p genbank.ListPaymentDuplicatesParams) {
	out := []genbank.BankPaymentDuplicatePair{}
	if h.payments == nil {
		c.JSON(http.StatusOK, genbank.BankPaymentDuplicateListResponse{Data: out})
		return
	}
	var pairs []apppaydedupe.Pair
	var err error
	switch {
	case p.Kind == nil && p.DocumentId == nil:
		pairs, err = h.payments.Suspected(c.Request.Context())
	case p.Kind != nil && p.DocumentId != nil && *p.DocumentId != "":
		kind, ok := kindOf(*p.Kind)
		if !ok {
			middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "kind must be invoice or incoming")
			return
		}
		pairs, err = h.payments.ForDocument(c.Request.Context(), kind, *p.DocumentId)
	default:
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "kind and document_id go together")
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	for _, pr := range pairs {
		d := pr.Document
		out = append(out, genbank.BankPaymentDuplicatePair{
			Document: genbank.BankPaymentDuplicateDocument{Kind: genbank.BankPaymentDuplicateKind(d.Kind), Id: d.ID, Number: d.Number,
				Party: d.Party, Currency: d.Currency, OwedMinor: d.Owed, PaidMinor: d.Paid},
			Keep: duplicatePayment(pr.Keep), Drop: duplicatePayment(pr.Drop), Reason: genbank.BankPaymentDuplicateReason(pr.Reason),
		})
	}
	c.JSON(http.StatusOK, genbank.BankPaymentDuplicateListResponse{Data: out})
}

func duplicatePayment(p paydedupe.Payment) genbank.BankPaymentDuplicatePayment {
	sources := []genbank.BankPaymentDuplicateSource{}
	for _, s := range p.Sources() {
		sources = append(sources, genbank.BankPaymentDuplicateSource(s))
	}
	return genbank.BankPaymentDuplicatePayment{Id: p.ID, PaidOn: openapi_types.Date{Time: p.PaidOn}, AmountMinor: p.AmountMinor,
		BankTransactionId: p.BankTransactionID, BookedOnAccount: p.LedgerAccountID != nil,
		Source: genbank.BankPaymentDuplicateSource(p.Source()), Sources: sources, CreatedAt: p.CreatedAt}
}

func (h *Handler) MergePaymentDuplicates(c *gin.Context) {
	var body genbank.BankPaymentDuplicateMergeInput
	if !bind(c, &body) {
		return
	}
	kind, ok := kindOf(body.Kind)
	if !ok || body.DocumentId == "" || body.KeepId == "" || body.DropId == "" {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "kind, document_id, keep_id and drop_id are required")
		return
	}
	if h.payments == nil {
		middleware.Fail(c, http.StatusConflict, "CONFLICT", "payments are not merged here")
		return
	}
	err := h.payments.Merge(c.Request.Context(), kind, body.DocumentId, body.KeepId, body.DropId)
	is := func(list []error) bool {
		for _, e := range list {
			if errors.Is(err, e) {
				return true
			}
		}
		return false
	}
	switch {
	case err == nil:
		c.Status(http.StatusNoContent)
	case errors.Is(err, apppaydedupe.ErrPaymentNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case is(paymentMergeConflict):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case is(paymentMergeInvalid):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		fail(c, err)
	}
}
