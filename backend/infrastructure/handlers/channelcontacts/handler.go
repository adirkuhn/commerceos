// Package channelcontacts serves the contact API a shop's own server calls
// for its signed-in customer (#344): server API key only, outside the JWT,
// limited per shop. No answer says whether an email is a customer's, but
// one: a WhatsApp link asked for with delivery "return" (#374), which only
// a server key gets.
package channelcontacts

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	genchannel "github.com/adirkuhn/commerceos/api/channelcontacts"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	apikeysDomain "github.com/adirkuhn/commerceos/domain/apikeys"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/infrastructure/httperrs"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Actor is who the customer's contact history names for a change made
// through the shop's site.
const Actor = "customer:shop"

type keyResolver interface {
	Execute(ctx context.Context, plaintextKey string) (apikeysDomain.ResolvedAPIKey, error)
}

type contacts interface {
	Read(ctx context.Context, email string) (appcustomers.ContactView, error)
	SetTracking(ctx context.Context, email, channel, actor string) error
	RequestEmailChange(ctx context.Context, email, newEmail, actor string) error
	SendWhatsAppLink(ctx context.Context, req appcustomers.LinkRequest) error
	WhatsAppLink(ctx context.Context, req appcustomers.LinkRequest) (*appcustomers.PhoneLink, error)
	StopWhatsApp(ctx context.Context, email, actor string) error
}

type limiter interface{ Allow(key string) bool }

type Handler struct{ contacts contacts }

var _ genchannel.ServerInterface = (*Handler)(nil)

func NewHandler(c contacts) *Handler { return &Handler{contacts: c} }

// Register mounts the routes on rg (outside the JWT, behind the spec's
// validator): each call needs a server key, and a shop makes at most what
// lim allows.
func Register(rg gin.IRouter, c contacts, keys keyResolver, lim limiter) {
	genchannel.RegisterHandlersWithOptions(rg, NewHandler(c), genchannel.GinServerOptions{
		Middlewares: []genchannel.MiddlewareFunc{serverKey(keys, lim)},
	})
}

// serverKey lets a call through with a server key, as that key's shop.
func serverKey(keys keyResolver, lim limiter) genchannel.MiddlewareFunc {
	return func(c *gin.Context) {
		key, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || key == "" {
			middleware.Fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "missing bearer token")
			return
		}
		resolved, err := keys.Execute(c.Request.Context(), key)
		if err != nil {
			// Same answer as a missing key: never tells which it was.
			middleware.Fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid api key")
			return
		}
		if resolved.Kind != apikeysDomain.KindServer {
			middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", apikeysDomain.ErrServerKeyRequired)
			return
		}
		if !lim.Allow(resolved.TenantID) {
			middleware.FailErr(c, http.StatusTooManyRequests, "RATE_LIMITED", httperrs.ErrRateLimited)
			return
		}
		c.Request = c.Request.WithContext(tenant.WithTenantID(c.Request.Context(), resolved.TenantID))
	}
}

func (h *Handler) ReadContact(c *gin.Context) {
	var req genchannel.CustomerRef
	if !bind(c, &req) {
		return
	}
	v, err := h.contacts.Read(c.Request.Context(), req.Email)
	if fail(c, err) {
		return
	}
	c.JSON(http.StatusOK, genchannel.ContactResponse{Data: genchannel.Contact{
		TrackingChannel: genchannel.TrackingChannel(v.TrackingChannel), WhatsappConfirmed: v.WhatsAppConfirmed,
	}})
}

func (h *Handler) SetTracking(c *gin.Context) {
	var req genchannel.TrackingInput
	if bind(c, &req) {
		accept(c, h.contacts.SetTracking(c.Request.Context(), req.Email, string(req.TrackingChannel), Actor))
	}
}

func (h *Handler) RequestEmailChange(c *gin.Context) {
	var req genchannel.EmailChangeInput
	if bind(c, &req) {
		accept(c, h.contacts.RequestEmailChange(c.Request.Context(), req.Email, req.NewEmail, Actor))
	}
}

// SendWhatsAppLink emails the customer the link, or with delivery
// "return" answers with it for the shop's server to redirect to (#374).
func (h *Handler) SendWhatsAppLink(c *gin.Context) {
	var in genchannel.WhatsAppLinkInput
	if !bind(c, &in) {
		return
	}
	req := appcustomers.LinkRequest{Email: in.Email}
	if in.OrderNumber != nil {
		req.OrderNumber = *in.OrderNumber
	}
	if in.ExternalOrderId != nil {
		req.ExternalOrderID = *in.ExternalOrderId
	}
	if in.TrackingChannel != nil {
		req.TrackingChannel = string(*in.TrackingChannel)
	}
	if in.Delivery == nil || *in.Delivery == genchannel.WhatsAppLinkInputDeliveryEmail {
		accept(c, h.contacts.SendWhatsAppLink(c.Request.Context(), req))
		return
	}
	link, err := h.contacts.WhatsAppLink(c.Request.Context(), req)
	if errors.Is(err, customersDomain.ErrPhoneLinkRateLimited) {
		middleware.FailErr(c, http.StatusTooManyRequests, "RATE_LIMITED", customersDomain.ErrPhoneLinkRateLimited)
		return
	}
	if fail(c, err) {
		return
	}
	var out genchannel.WhatsAppLink
	if link != nil {
		out.Url, out.ExpiresAt = &link.URL, &link.ExpiresAt
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, genchannel.WhatsAppLinkResponse{Data: out})
}

func (h *Handler) StopWhatsApp(c *gin.Context) {
	var req genchannel.CustomerRef
	if bind(c, &req) {
		accept(c, h.contacts.StopWhatsApp(c.Request.Context(), req.Email, Actor))
	}
}

func bind(c *gin.Context, req any) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return false
	}
	return true
}

func accept(c *gin.Context, err error) {
	if !fail(c, err) {
		c.JSON(http.StatusAccepted, genchannel.AcceptedAnswerResponse{Data: genchannel.AcceptedAnswer{Accepted: true}})
	}
}

// refused are what the caller got wrong; nothing in them is about the
// customer.
var refused = []error{
	customersDomain.ErrInvalidEmail, customersDomain.ErrEmailRequired, customersDomain.ErrInvalidTrackingChannel,
	customersDomain.ErrWhatsAppShopNumberMissing, customersDomain.ErrWhatsAppNotConnected,
}

func fail(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	for _, r := range refused {
		if errors.Is(err, r) {
			middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", r)
			return true
		}
	}
	middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	return true
}
