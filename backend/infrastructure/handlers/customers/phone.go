package customers

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type sendPhoneCode interface {
	Execute(ctx context.Context, customerID, phone string) (*customersDomain.PhoneVerification, error)
}

type confirmPhone interface {
	Execute(ctx context.Context, customerID, verificationID, code, actor string) (*customersDomain.Customer, error)
}

type createPhoneLink interface {
	Execute(ctx context.Context, customerID string) (*appcustomers.PhoneLink, error)
}

type stopWhatsApp interface {
	Execute(ctx context.Context, customerID, actor string) (*customersDomain.Customer, error)
}

// phoneUseCases confirm and stop a customer's WhatsApp number (#344).
type phoneUseCases struct {
	send    sendPhoneCode
	confirm confirmPhone
	stop    stopWhatsApp
	link    createPhoneLink
}

// WithPhones serves confirming a customer's WhatsApp number and stopping it.
func (h *Handler) WithPhones(send sendPhoneCode, confirm confirmPhone, stop stopWhatsApp, link createPhoneLink) *Handler {
	h.phones = phoneUseCases{send: send, confirm: confirm, stop: stop, link: link}
	return h
}

func (h *Handler) SendCustomerPhoneCode(c *gin.Context, id gencustomers.Id) {
	var body gencustomers.PhoneCodeInput
	if err := c.ShouldBindJSON(&body); err != nil {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "phone is required")
		return
	}
	v, err := h.phones.send.Execute(c.Request.Context(), id, body.Phone)
	if err := phoneError(c, err); err != nil {
		return
	}
	c.JSON(http.StatusCreated, gencustomers.PhoneVerificationResponse{Data: gencustomers.PhoneVerification{Id: v.ID, Phone: v.PhoneE164, ExpiresAt: v.ExpiresAt}})
}

func (h *Handler) ConfirmCustomerPhone(c *gin.Context, id gencustomers.Id, verificationID string) {
	var body gencustomers.PhoneConfirmInput
	if err := c.ShouldBindJSON(&body); err != nil {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "code is required")
		return
	}
	cust, err := h.phones.confirm.Execute(c.Request.Context(), id, verificationID, body.Code, tenant.UserIDFromContext(c.Request.Context()))
	if err := phoneError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenCustomer(*cust))
}

func (h *Handler) CreateCustomerPhoneLink(c *gin.Context, id gencustomers.Id) {
	l, err := h.phones.link.Execute(c.Request.Context(), id)
	if err := phoneError(c, err); err != nil {
		return
	}
	c.JSON(http.StatusCreated, gencustomers.PhoneLinkResponse{Data: gencustomers.PhoneLink{Id: l.VerificationID, Url: l.URL, Text: l.Text, ExpiresAt: l.ExpiresAt}})
}

func (h *Handler) StopCustomerWhatsApp(c *gin.Context, id gencustomers.Id) {
	cust, err := h.phones.stop.Execute(c.Request.Context(), id, tenant.UserIDFromContext(c.Request.Context()))
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenCustomer(*cust))
}

// phoneError answers the number's errors, then the customer's (mapError).
func phoneError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, customersDomain.ErrPhoneVerificationNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, customersDomain.ErrPhoneInUse), errors.Is(err, customersDomain.ErrWhatsAppNotConnected),
		errors.Is(err, customersDomain.ErrWhatsAppShopNumberMissing):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, customersDomain.ErrPhoneCodeRateLimited):
		middleware.FailErr(c, http.StatusTooManyRequests, "RATE_LIMITED", err)
	case errors.Is(err, customersDomain.ErrInvalidPhone), errors.Is(err, customersDomain.ErrPhoneCodeWrong),
		errors.Is(err, customersDomain.ErrPhoneCodeExpired), errors.Is(err, customersDomain.ErrPhoneCodeUsed),
		errors.Is(err, customersDomain.ErrPhoneCodeTooManyAttempts):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		return mapError(c, err)
	}
	return err
}
