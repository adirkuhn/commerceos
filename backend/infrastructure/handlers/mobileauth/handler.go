package mobileauth

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genmobileauth "github.com/adirkuhn/commerceos/api/mobileauth"
	appiam "github.com/adirkuhn/commerceos/application/iam"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/httperrs"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// MinAppVersion is the oldest CommerceOS app this server works with.
const MinAppVersion = "1.0.0"

// appName is what the app shows for this server.
const appName = "CommerceOS"

// The token exchange is tried once per sign-in; the session at every app
// start and on every 401 (several phones may share one shop IP).
const (
	limitWindow    = 5 * time.Minute
	tokenMaxTries  = 20
	sessionMaxHits = 120
)

type exchangeUC interface {
	Execute(ctx context.Context, code, verifier string) (*appiam.DeviceLogin, error)
}
type sessionUC interface {
	Execute(ctx context.Context, deviceToken string) (*appiam.DeviceSession, error)
}

type Handler struct {
	exchange     exchangeUC
	session      sessionUC
	loginURL     string
	tokenLimit   *middleware.IPRateLimiter
	sessionLimit *middleware.IPRateLimiter
}

func NewHandler(exchange exchangeUC, session sessionUC, frontendBaseURL string, tokenLimit, sessionLimit *middleware.IPRateLimiter) *Handler {
	return &Handler{
		exchange: exchange, session: session,
		loginURL:   strings.TrimRight(frontendBaseURL, "/") + "/mobile-login",
		tokenLimit: tokenLimit, sessionLimit: sessionLimit,
	}
}

var _ genmobileauth.ServerInterface = (*Handler)(nil)

// Register mounts the public routes. rg must have NO JWT middleware --
// the app has no token yet (see api/mobileauth/generate.go).
func Register(rg gin.IRouter, db *gorm.DB, jwtSecret []byte, frontendBaseURL string) {
	devices := repositories.NewDeviceRepo(db)
	outbox := repositories.NewOutboxRepository(db)
	h := NewHandler(
		appiam.NewExchangeDeviceCodeUseCase(db, repositories.NewDeviceAuthorizationRepo(db), devices,
			repositories.NewCompanyProfileRepo(db), jwtSecret, outbox),
		appiam.NewStartDeviceSessionUseCase(db, devices, jwtSecret, outbox),
		frontendBaseURL,
		middleware.NewIPRateLimiter(tokenMaxTries, limitWindow),
		middleware.NewIPRateLimiter(sessionMaxHits, limitWindow),
	)
	genmobileauth.RegisterHandlers(rg, h)
}

func (h *Handler) GetMobileConfig(c *gin.Context) {
	middleware.OK(c, genmobileauth.MobileConfig{Name: appName, LoginUrl: h.loginURL, MinAppVersion: MinAppVersion})
}

func (h *Handler) ExchangeDeviceCode(c *gin.Context) {
	if !h.tokenLimit.Allow(c.ClientIP()) {
		middleware.FailErr(c, http.StatusTooManyRequests, "RATE_LIMITED", httperrs.ErrRateLimited)
		return
	}
	var req genmobileauth.ExchangeDeviceCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	login, err := h.exchange.Execute(c.Request.Context(), req.Code, req.CodeVerifier)
	if err != nil {
		if errors.Is(err, iamDomain.ErrDeviceCodeInvalid) {
			middleware.FailErr(c, http.StatusBadRequest, "BAD_REQUEST", err)
			return
		}
		internal(c, err)
		return
	}
	middleware.OK(c, genmobileauth.DeviceLogin{
		DeviceId: login.DeviceID, DeviceToken: login.DeviceToken,
		AccessToken: login.Session.AccessToken, AccessExpiresAt: login.Session.ExpiresAt,
		User:   genmobileauth.DeviceUser{Id: login.UserID, Role: login.Role},
		Tenant: genmobileauth.DeviceTenant{Id: login.TenantID, Name: login.TenantName},
	})
}

func (h *Handler) StartDeviceSession(c *gin.Context) {
	if !h.sessionLimit.Allow(c.ClientIP()) {
		middleware.FailErr(c, http.StatusTooManyRequests, "RATE_LIMITED", httperrs.ErrRateLimited)
		return
	}
	var req genmobileauth.StartDeviceSessionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	s, err := h.session.Execute(c.Request.Context(), req.DeviceToken)
	if err != nil {
		if errors.Is(err, iamDomain.ErrDeviceRevoked) {
			middleware.FailErr(c, http.StatusUnauthorized, "UNAUTHORIZED", err)
			return
		}
		internal(c, err)
		return
	}
	middleware.OK(c, genmobileauth.DeviceSession{AccessToken: s.AccessToken, AccessExpiresAt: s.ExpiresAt})
}

func internal(c *gin.Context, err error) {
	log.Printf("mobileauth: unhandled error: %v", err)
	middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
}
