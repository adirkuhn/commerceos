// Package emailchangeonline serves the public page where a customer
// confirms a new email address (#344): no sign-in, the link's token is the
// only credential, rate limited per IP.
package emailchangeonline

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	genonline "github.com/adirkuhn/commerceos/api/emailchangeonline"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/infrastructure/httperrs"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type confirmer interface {
	Execute(ctx context.Context, token string) error
}

// Handler answers the confirmation; it says nothing about the customer.
type Handler struct{ confirm confirmer }

var _ genonline.ServerInterface = (*Handler)(nil)

func NewHandler(confirm confirmer) *Handler { return &Handler{confirm: confirm} }

// Register mounts the route on rg (outside the JWT, behind the spec's
// validator), limited per IP.
func Register(rg gin.IRouter, confirm confirmer, limiter *middleware.IPRateLimiter) {
	genonline.RegisterHandlersWithOptions(rg, NewHandler(confirm), genonline.GinServerOptions{
		Middlewares: []genonline.MiddlewareFunc{func(c *gin.Context) {
			if !limiter.Allow(c.ClientIP()) {
				middleware.FailErr(c, http.StatusTooManyRequests, "RATE_LIMITED", httperrs.ErrRateLimited)
			}
		}},
	})
}

func (h *Handler) ConfirmEmailChange(c *gin.Context, token genonline.Token) {
	err := h.confirm.Execute(c.Request.Context(), token)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, genonline.ConfirmedResponse{Data: genonline.Confirmed{Status: genonline.ConfirmedStatusConfirmed}})
	case errors.Is(err, customersDomain.ErrEmailChangeNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", customersDomain.ErrEmailChangeNotFound)
	case errors.Is(err, customersDomain.ErrEmailChangeExpired):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", customersDomain.ErrEmailChangeExpired)
	case errors.Is(err, customersDomain.ErrEmailChangeNotPending):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", customersDomain.ErrEmailChangeNotPending)
	default:
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
}
