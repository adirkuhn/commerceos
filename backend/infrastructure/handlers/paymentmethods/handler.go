// Package paymentmethods serves the payment methods API
// (api/paymentmethods).
package paymentmethods

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genpm "github.com/adirkuhn/commerceos/api/paymentmethods"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	apppm "github.com/adirkuhn/commerceos/application/paymentmethods"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type service interface {
	Overview(ctx context.Context) (apppm.Overview, error)
	Save(ctx context.Context, in []apppm.Input, unset []apppm.Ref) (apppm.Overview, error)
	Method(ctx context.Context, channel, code string) (apppm.Detail, error)
}

type Handler struct{ svc service }

func NewHandler(svc service) *Handler { return &Handler{svc: svc} }

var _ genpm.ServerInterface = (*Handler)(nil)

// Register mounts the payment method routes on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer) {
	genpm.RegisterHandlers(rg, NewHandler(apppm.NewService(db, repositories.NewPaymentMethodRepo(db), outbox)))
}

func (h *Handler) ListPaymentMethods(c *gin.Context) {
	o, err := h.svc.Overview(c.Request.Context())
	answer(c, o, err)
}

func (h *Handler) UpdatePaymentMethods(c *gin.Context) {
	var req genpm.PaymentMethodsInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := make([]apppm.Input, len(req.Methods))
	for i, m := range req.Methods {
		in[i] = apppm.Input{Channel: string(m.Channel), Code: m.Code, Name: m.Name, Kind: string(m.Kind),
			AccountID: m.AccountId, NotPaidAtCheckout: m.NotPaidAtCheckout}
	}
	unset := make([]apppm.Ref, len(req.Unset))
	for i, r := range req.Unset {
		unset[i] = apppm.Ref{Channel: string(r.Channel), Code: r.Code}
	}
	if len(in)+len(unset) == 0 {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "nothing to set or unset")
		return
	}
	o, err := h.svc.Save(c.Request.Context(), in, unset)
	answer(c, o, err)
}

func (h *Handler) GetPaymentMethod(c *gin.Context, params genpm.GetPaymentMethodParams) {
	d, err := h.svc.Method(c.Request.Context(), string(params.Channel), params.Code)
	if err != nil {
		fail(c, err)
		return
	}
	recent := make([]genpm.RecentOrder, len(d.Recent))
	for i, o := range d.Recent {
		recent[i] = genpm.RecentOrder{Id: o.ID, Number: o.Number, OccurredAt: o.OccurredAt, TotalMinor: o.TotalMinor, Currency: o.Currency}
	}
	data := genpm.PaymentMethodDetail{Channel: genpm.PaymentChannel(d.Channel), Code: d.Code, Name: d.Name, Kind: genpm.PaymentMethodKind(d.Kind),
		AccountId: d.AccountID, NotPaidAtCheckout: d.NotPaidAtCheckout, Saved: d.Saved, RecentOrders: recent}
	c.JSON(http.StatusOK, genpm.PaymentMethodDetailResponse{Data: &data})
}

func toGenMethod(e apppm.Entry) genpm.PaymentMethod {
	m := genpm.PaymentMethod{Channel: genpm.PaymentChannel(e.Channel), Code: e.Code, Name: e.Name, Kind: genpm.PaymentMethodKind(e.Kind),
		AccountId: e.AccountID, NotPaidAtCheckout: e.NotPaidAtCheckout, Title: e.Title, OrderCount: e.Orders,
		LastSeenAt: e.LastSeen, Saved: e.Saved}
	if e.Suggestion != nil {
		m.Suggestion = &genpm.PaymentMethodSuggestion{AccountId: e.Suggestion.AccountID, NotPaidAtCheckout: e.Suggestion.NotPaidAtCheckout}
	}
	return m
}

func answer(c *gin.Context, o apppm.Overview, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	data := genpm.PaymentMethods{Methods: make([]genpm.PaymentMethod, len(o.Methods)), Accounts: make([]genpm.PaymentAccount, len(o.Accounts)),
		WithoutMethod: make([]genpm.PaymentMethodsWithout, len(o.WithoutMethod))}
	for i, w := range o.WithoutMethod {
		data.WithoutMethod[i] = genpm.PaymentMethodsWithout{Channel: genpm.PaymentChannel(w.Channel), OrderCount: w.Orders, LastSeenAt: w.LastSeen}
	}
	for i, e := range o.Methods {
		data.Methods[i] = toGenMethod(e)
	}
	for i, a := range o.Accounts {
		data.Accounts[i] = genpm.PaymentAccount{Id: a.ID, Name: a.Name, Kind: genpm.PaymentAccountKind(a.Kind),
			Provider: genpm.PaymentAccountProvider(a.Provider), Active: a.Active, LedgerCode: a.LedgerCode}
	}
	c.JSON(http.StatusOK, genpm.PaymentMethodsResponse{Data: &data})
}

func fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, paymentmethods.ErrNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, paymentmethods.ErrInvalid), errors.Is(err, paymentmethods.ErrNameInvalid), errors.Is(err, paymentmethods.ErrKindInvalid),
		errors.Is(err, paymentmethods.ErrAccountAndNotPaid), errors.Is(err, paymentmethods.ErrAccountNotFound), errors.Is(err, paymentmethods.ErrTwice):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("paymentmethods: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
}
