package devices

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	gendevices "github.com/adirkuhn/commerceos/api/devices"
	appiam "github.com/adirkuhn/commerceos/application/iam"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/httperrs"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// ── Use-case interfaces (defined at point of use — ISP) ──────────────────────

type createAuthorizationUC interface {
	Execute(ctx context.Context, in appiam.CreateDeviceAuthorizationInput) (*appiam.DeviceAuthorizationCode, error)
}
type listDevicesUC interface {
	Execute(ctx context.Context, all bool) ([]iamDomain.Device, error)
}
type revokeDeviceUC interface {
	Execute(ctx context.Context, id string) error
}
type revokeUserDevicesUC interface {
	Execute(ctx context.Context, userID string) (int, error)
}

type Handler struct {
	createAuthorization createAuthorizationUC
	list                listDevicesUC
	revoke              revokeDeviceUC
	revokeUser          revokeUserDevicesUC
}

func NewHandler(createAuthorization createAuthorizationUC, list listDevicesUC, revoke revokeDeviceUC, revokeUser revokeUserDevicesUC) *Handler {
	return &Handler{createAuthorization: createAuthorization, list: list, revoke: revoke, revokeUser: revokeUser}
}

var _ gendevices.ServerInterface = (*Handler)(nil)

// Register mounts the routes on rg, which sits behind middleware.JWT and
// the role guard (route_access.go lets every role connect, list and
// revoke its own phones; revoking a user's phones is owner/admin).
func Register(rg gin.IRouter, db *gorm.DB) {
	devices := repositories.NewDeviceRepo(db)
	outbox := repositories.NewOutboxRepository(db)
	h := NewHandler(
		appiam.NewCreateDeviceAuthorizationUseCase(db, repositories.NewDeviceAuthorizationRepo(db), outbox),
		appiam.NewListDevicesUseCase(db, devices),
		appiam.NewRevokeDeviceUseCase(db, devices, outbox),
		appiam.NewRevokeUserDevicesUseCase(db, devices, outbox),
	)
	gendevices.RegisterHandlers(rg, h)
}

func (h *Handler) CreateDeviceAuthorization(c *gin.Context) {
	var req gendevices.CreateDeviceAuthorizationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if req.CodeChallenge == "" || req.DeviceName == "" {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", httperrs.ErrRequiredFieldsMissing)
		return
	}
	got, err := h.createAuthorization.Execute(c.Request.Context(), appiam.CreateDeviceAuthorizationInput{
		CodeChallenge: req.CodeChallenge, DeviceName: req.DeviceName,
	})
	if fail(c, err) {
		return
	}
	data := gendevices.DeviceAuthorization{Code: got.Code, ExpiresAt: got.ExpiresAt}
	c.JSON(http.StatusCreated, gin.H{"data": data, "error": nil})
}

func (h *Handler) ListDevices(c *gin.Context, params gendevices.ListDevicesParams) {
	ds, err := h.list.Execute(c.Request.Context(), params.All != nil && *params.All)
	if fail(c, err) {
		return
	}
	items := make([]gendevices.Device, len(ds))
	for i, d := range ds {
		items[i] = gendevices.Device{
			Id: d.ID, UserId: d.UserID, Name: d.Name, CreatedAt: d.CreatedAt,
			LastSeenAt: d.LastSeenAt, RevokedAt: d.RevokedAt,
		}
	}
	middleware.OK(c, gendevices.DeviceList{Items: items})
}

func (h *Handler) RevokeDevice(c *gin.Context, id gendevices.Id) {
	if fail(c, h.revoke.Execute(c.Request.Context(), id)) {
		return
	}
	middleware.OK(c, nil)
}

func (h *Handler) RevokeUserDevices(c *gin.Context, userID string) {
	n, err := h.revokeUser.Execute(c.Request.Context(), userID)
	if fail(c, err) {
		return
	}
	middleware.OK(c, gendevices.RevokedCount{Revoked: n})
}

// fail writes the error response; true when there was one.
func fail(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, iamDomain.ErrDeviceNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, iamDomain.ErrDeviceRoleNotAllowed), errors.Is(err, iamDomain.ErrDeviceShopRequired),
		errors.Is(err, iamDomain.ErrDeviceSignInRequired):
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
	case errors.Is(err, iamDomain.ErrDeviceChallengeInvalid), errors.Is(err, iamDomain.ErrDeviceNameInvalid):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("devices: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return true
}
