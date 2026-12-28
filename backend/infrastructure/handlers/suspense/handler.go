// Package suspense serves the "To classify" API (api/suspense).
package suspense

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	gensuspense "github.com/adirkuhn/commerceos/api/suspense"
	appsuspense "github.com/adirkuhn/commerceos/application/suspense"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/suspense"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// Service is application/suspense.
type Service interface {
	Summary(ctx context.Context) (suspense.Summary, error)
	WaitingPayments(ctx context.Context, f suspense.Filter) ([]appsuspense.WaitingPayment, int, error)
	BookElsewhere(ctx context.Context, kind suspense.PaymentKind, paymentID, accountID string) error
}

type Handler struct{ svc Service }

var _ gensuspense.ServerInterface = (*Handler)(nil)

func NewHandler(svc Service) *Handler { return &Handler{svc: svc} }

// Mount registers h on rg. Who may book is the API's RoleGuard's (the
// route's rule): owners and admins, and a user whose group holds it.
func Mount(rg gin.IRouter, h *Handler) {
	gensuspense.RegisterHandlers(rg, h)
}

func fail(c *gin.Context, err error) {
	var coded *errs.Coded
	switch {
	case errors.Is(err, suspense.ErrPaymentNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, periods.ErrLocked), errors.Is(err, periods.ErrBeforeBooks):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.As(err, &coded):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("suspense: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
	}
}

func uid(s string) openapi_types.UUID {
	id, _ := uuid.Parse(s)
	return id
}

func optUID(s *string) *openapi_types.UUID {
	if s == nil || *s == "" {
		return nil
	}
	id := uid(*s)
	return &id
}

func date(t time.Time) openapi_types.Date { return openapi_types.Date{Time: t} }

func totals(t suspense.Totals) gensuspense.Totals {
	return gensuspense.Totals{Count: t.Count, MoneyInMinor: t.MoneyInMinor}
}

func (h *Handler) GetSuspenseAccount(c *gin.Context) {
	s, err := h.svc.Summary(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gensuspense.SuspenseSummaryResponse{Data: gensuspense.SuspenseSummary{
		AccountId: optUID(&s.AccountID), BalanceMinor: s.BalanceMinor, Bank: totals(s.Bank), Payments: totals(s.Payments),
		OtherMinor: s.OtherMinor, Clear: s.Clear(),
	}})
}

func (h *Handler) ListWaitingPayments(c *gin.Context, p gensuspense.ListWaitingPaymentsParams) {
	f := suspense.Filter{}
	if p.Direction != nil {
		f.Direction = string(*p.Direction)
	}
	if p.Q != nil {
		f.Text = *p.Q
	}
	if p.From != nil {
		f.From = &p.From.Time
	}
	if p.To != nil {
		f.To = &p.To.Time
	}
	if p.Page != nil {
		f.Page = *p.Page
	}
	if p.PerPage != nil {
		f.PerPage = *p.PerPage
	}
	list, total, err := h.svc.WaitingPayments(c.Request.Context(), f)
	if err != nil {
		fail(c, err)
		return
	}
	out := gensuspense.WaitingPaymentListResponse{Data: make([]gensuspense.WaitingPayment, len(list))}
	for i, w := range list {
		out.Data[i] = waitingPayment(w)
	}
	out.Meta.Page, out.Meta.PerPage, out.Meta.Total = max(f.Page, 1), f.PerPage, total
	if out.Meta.PerPage <= 0 {
		out.Meta.PerPage = len(list)
	}
	c.JSON(http.StatusOK, out)
}

func waitingPayment(w appsuspense.WaitingPayment) gensuspense.WaitingPayment {
	p := w.Payment
	out := gensuspense.WaitingPayment{Kind: gensuspense.WaitingPaymentKind(p.Kind), Id: uid(p.ID), DocumentId: uid(p.DocumentID),
		DocumentLabel: p.DocumentLabel, PartyId: optUID(p.PartyID), PartyName: p.PartyName, PaidOn: date(p.PaidOn),
		AmountMinor: p.AmountMinor, MoneyInMinor: p.MoneyIn(), Currency: p.Currency, Note: p.Note}
	if m := w.Match; m != nil {
		t := m.Transaction
		s := gensuspense.SuggestedTransaction{Id: uid(t.ID), AccountId: uid(t.AccountID), AccountName: m.AccountName,
			BookingDate: date(t.BookingDate), AmountMinor: t.AmountMinor, OpenMinor: t.OpenMinor(),
			CounterpartyName: t.CounterpartyName, Description: t.Description, Reasons: reasons(m.Reasons)}
		if m.BookedOn != nil {
			d := date(*m.BookedOn)
			s.BookedOn = &d
		}
		out.Match = &s
	}
	return out
}

func reasons(rs []banking.Reason) []gensuspense.MatchReason {
	out := make([]gensuspense.MatchReason, len(rs))
	for i, r := range rs {
		out[i] = gensuspense.MatchReason(r)
	}
	return out
}

func (h *Handler) BookWaitingPaymentElsewhere(c *gin.Context, kind gensuspense.WaitingPaymentKind, paymentID openapi_types.UUID) {
	var in gensuspense.BookElsewhereInput
	if err := c.ShouldBindJSON(&in); err != nil || in.LedgerAccountId == uuid.Nil {
		middleware.Fail(c, http.StatusBadRequest, "BAD_REQUEST", "ledger_account_id is required")
		return
	}
	if err := h.svc.BookElsewhere(c.Request.Context(), suspense.PaymentKind(kind), paymentID.String(), in.LedgerAccountId.String()); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
