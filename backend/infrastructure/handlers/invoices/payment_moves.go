package invoices

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	"github.com/adirkuhn/commerceos/application/paymentmoves"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// paymentMover moves booked payments to another money account (#325).
type paymentMover interface {
	Preview(ctx context.Context, fromID, toID string, f invoices.PaymentMoveFilter) (paymentmoves.Preview, error)
	Move(ctx context.Context, fromID, toID string, paymentIDs []string) ([]paymentmoves.Outcome, error)
}

// moveRoles may move payments: the shop's owner and admins, in their own
// shop.
var moveRoles = middleware.RequireRole(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin)

var errPaymentMovesNotWired = errors.New("invoicesHandler: payment moves not wired")

// WithPaymentMoves lets the handler move booked payments.
func (h *Handler) WithPaymentMoves(m paymentMover) *Handler {
	h.moves = m
	return h
}

// PreviewPaymentMoves -- POST /invoices/payment-moves/preview.
func (h *Handler) PreviewPaymentMoves(c *gin.Context) {
	if moveRoles(c); c.IsAborted() {
		return
	}
	if h.moves == nil {
		fail(c, errPaymentMovesNotWired)
		return
	}
	var in geninvoices.PaymentMovesPreviewInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	f := invoices.PaymentMoveFilter{From: in.From.Time, To: in.To.Time, Sources: list(in.Sources), PaymentMethods: list(in.PaymentMethods),
		WithoutOrder: flag(in.WithoutOrder), NumberPrefix: deref(in.NumberPrefix)}
	p, err := h.moves.Preview(c.Request.Context(), in.FromAccountId, in.ToAccountId, f)
	if err != nil {
		failMove(c, err)
		return
	}
	data := geninvoices.PaymentMovesPreview{FromAccount: moveAccount(p.From), ToAccount: moveAccount(p.To), Count: p.Count, TotalMinor: p.TotalMinor,
		More: p.More, Payments: make([]geninvoices.PaymentMoveCheck, len(p.Payments))}
	for i, x := range p.Payments {
		data.Payments[i] = geninvoices.PaymentMoveCheck{PaymentId: x.PaymentID, InvoiceId: x.InvoiceID, InvoiceNumber: x.InvoiceNumber,
			SalesOrderId: x.SalesOrderID, PaidOn: openapi_types.Date{Time: x.PaidOn}, BooksOn: openapi_types.Date{Time: x.BooksOn},
			Locked: x.Locked, AmountMinor: x.AmountMinor, Currency: x.Currency, Movable: x.Err == nil, ErrorCode: errorCode(x.Err)}
	}
	c.JSON(http.StatusOK, geninvoices.PaymentMovesPreviewResponse{Data: data})
}

// MovePayments -- POST /invoices/payment-moves.
func (h *Handler) MovePayments(c *gin.Context) {
	if moveRoles(c); c.IsAborted() {
		return
	}
	if h.moves == nil {
		fail(c, errPaymentMovesNotWired)
		return
	}
	var in geninvoices.MovePaymentsInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	outcomes, err := h.moves.Move(c.Request.Context(), in.FromAccountId, in.ToAccountId, in.PaymentIds)
	if err != nil {
		failMove(c, err)
		return
	}
	data := make([]geninvoices.PaymentMoveOutcome, len(outcomes))
	for i, o := range outcomes {
		data[i] = geninvoices.PaymentMoveOutcome{PaymentId: o.PaymentID, Ok: o.Err == nil, ErrorCode: errorCode(o.Err)}
		if o.Err != nil && *data[i].ErrorCode == "INTERNAL" {
			log.Printf("payment moves: payment %s: %v", o.PaymentID, o.Err)
		}
	}
	c.JSON(http.StatusOK, geninvoices.MovePaymentsResponse{Data: data})
}

func moveAccount(a paymentmoves.Account) geninvoices.PaymentMoveAccount {
	return geninvoices.PaymentMoveAccount{Id: a.ID, Name: a.Name, Currency: a.Currency, BalanceMinor: a.BalanceMinor, AfterMinor: a.AfterMinor}
}

func failMove(c *gin.Context, err error) {
	switch {
	case errors.Is(err, banking.ErrNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, invoices.ErrPaymentMoveRange), errors.Is(err, invoices.ErrPaymentMoveAccounts), errors.Is(err, invoices.ErrPaymentMoveNoLedger),
		errors.Is(err, invoices.ErrPaymentMoveCurrency), errors.Is(err, invoices.ErrPaymentMoveEmpty), errors.Is(err, invoices.ErrPaymentMoveTooMany):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		fail(c, err)
	}
}
