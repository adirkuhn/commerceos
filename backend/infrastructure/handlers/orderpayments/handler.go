// Package orderpayments wires the admin-only (JWT) Order Payments Backfill
// API (see api/orderpayments's doc comment) to its use case.
package orderpayments

import (
	"context"
	"errors"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genorderpayments "github.com/adirkuhn/commerceos/api/orderpayments"
	appchannels "github.com/adirkuhn/commerceos/application/channels"
	apposting "github.com/adirkuhn/commerceos/application/posting"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type backfillUC interface {
	Execute(ctx context.Context, in appchannels.BackfillWooOrderPaymentsInput) (*appchannels.BackfillWooOrderPaymentsResult, error)
}

type chargeLinesUC interface {
	Execute(ctx context.Context, in appchannels.BackfillOrderChargeLinesInput) (*appchannels.BackfillOrderChargeLinesResult, error)
}

type missingLinesUC interface {
	Execute(ctx context.Context, in appchannels.BackfillOrderMissingLinesInput) (*appchannels.BackfillOrderMissingLinesResult, error)
}

type Handler struct {
	backfill     backfillUC
	chargeLines  chargeLinesUC
	missingLines missingLinesUC
}

func NewHandler(backfill backfillUC, chargeLines chargeLinesUC, missingLines missingLinesUC) *Handler {
	return &Handler{backfill: backfill, chargeLines: chargeLines, missingLines: missingLines}
}

var _ genorderpayments.ServerInterface = (*Handler)(nil)

func Register(rg gin.IRouter, db *gorm.DB, wooFactory integrationsDomain.WooClientFactory, encryptionSecret string) {
	orders := repositories.NewSalesOrderRepo(db)
	origins := appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db))
	clients := appchannels.NewWooConnectionClients(db, repositories.NewConnectionRepo(db), wooFactory, encryptionSecret)
	uc := appchannels.NewBackfillWooOrderPaymentsUseCase(db, orders, origins, clients, omshandler.NewUpdateSalesOrderUseCase(db))
	lines := repositories.NewSalesOrderLineItemRepo(db)
	outbox := repositories.NewOutboxRepository(db)
	vatCodes := apptax.NewSalesLineCodes(repositories.NewVATCodeRepo(db), repositories.NewExternalTaxClassLinkRepo(db),
		apposting.NewOrderProblems(repositories.NewPostingRepo(db), outbox, nil))
	chargeLines := appchannels.NewBackfillOrderChargeLinesUseCase(db, orders, orders, lines, origins, clients, vatCodes, outbox)
	missingLines := appchannels.NewBackfillOrderMissingLinesUseCase(db, orders, orders, lines, repositories.NewSKURepo(db), origins, clients, vatCodes, outbox)
	genorderpayments.RegisterHandlers(rg, NewHandler(uc, chargeLines, missingLines))
}

func (h *Handler) BackfillWooOrderPayments(c *gin.Context, id string) {
	var req genorderpayments.BackfillWooOrderPaymentsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
		return
	}
	in := appchannels.BackfillWooOrderPaymentsInput{ConnectionID: id}
	if req.Cursor != nil {
		in.Cursor = *req.Cursor
	}
	result, err := h.backfill.Execute(c.Request.Context(), in)
	if err := mapError(c, err); err != nil {
		return
	}
	var next *string
	if result.NextCursor != "" {
		next = &result.NextCursor
	}
	errs := result.Errors
	if errs == nil {
		errs = []string{}
	}
	middleware.OK(c, genorderpayments.BackfillWooOrderPaymentsResult{
		Checked: result.Checked, Updated: result.Updated, Errors: errs, NextCursor: next,
	})
}

func (h *Handler) BackfillOrderChargeLines(c *gin.Context) {
	var req genorderpayments.BackfillOrderChargeLinesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
		return
	}
	in := appchannels.BackfillOrderChargeLinesInput{}
	if req.Cursor != nil {
		in.Cursor = *req.Cursor
	}
	result, err := h.chargeLines.Execute(c.Request.Context(), in)
	if err := mapError(c, err); err != nil {
		return
	}
	var next *string
	if result.NextCursor != "" {
		next = &result.NextCursor
	}
	middleware.OK(c, genorderpayments.BackfillOrderChargeLinesResult{
		Processed: result.Processed, LinesCreated: result.LinesCreated,
		OffTotal: orEmpty(result.OffTotal), Errors: orEmpty(result.Errors), NextCursor: next,
	})
}

func (h *Handler) BackfillOrderMissingLines(c *gin.Context) {
	var req genorderpayments.BackfillOrderMissingLinesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
		return
	}
	in := appchannels.BackfillOrderMissingLinesInput{}
	if req.Cursor != nil {
		in.Cursor = *req.Cursor
	}
	result, err := h.missingLines.Execute(c.Request.Context(), in)
	if err := mapError(c, err); err != nil {
		return
	}
	var next *string
	if result.NextCursor != "" {
		next = &result.NextCursor
	}
	stillOff := make([]genorderpayments.OrderStillOffTotal, len(result.StillOff))
	for i, o := range result.StillOff {
		stillOff[i] = genorderpayments.OrderStillOffTotal{Number: o.Number, Reason: genorderpayments.OrderStillOffTotalReason(o.Reason), OffByMinorUnits: o.OffByMinorUnits}
	}
	middleware.OK(c, genorderpayments.BackfillOrderMissingLinesResult{
		Processed: result.Processed, LinesCreated: result.LinesCreated, UnlinkedLines: result.UnlinkedLines,
		StillOff: stillOff, Errors: orEmpty(result.Errors), NextCursor: next,
	})
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, integrationsDomain.ErrConnectionNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, integrationsDomain.ErrProviderNotSupported), errors.Is(err, appchannels.ErrInvalidBackfillCursor):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "INVALID_REQUEST", err)
	case errors.Is(err, integrationsDomain.ErrWooRequestFailed):
		middleware.FailErr(c, http.StatusBadGateway, "UPSTREAM_ERROR", err)
	default:
		log.Printf("orderpayments: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}
