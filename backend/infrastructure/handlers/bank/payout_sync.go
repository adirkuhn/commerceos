package bank

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/revolut"
	stripeclient "github.com/adirkuhn/commerceos/infrastructure/stripe"
)

// payoutSyncService reads provider accounts' payout reports (#329).
type payoutSyncService interface {
	Get(ctx context.Context, accountID string) (*banking.PayoutSync, error)
	Link(ctx context.Context, accountID, connectionID string, syncFrom time.Time) (*banking.PayoutSync, error)
	Unlink(ctx context.Context, accountID string) error
	SyncNow(ctx context.Context, accountID string) (*banking.PayoutSync, error)
}

var (
	errPayoutSyncNotWired = errors.New("bankHandler: payout sync not wired")
	errPayoutSyncInput    = errors.New("connection_id and sync_from are required")
)

// PayoutSources makes a report source for each provider read
// automatically.
type PayoutSources struct{ Stripe stripeclient.ClientFactory }

func (p PayoutSources) NewPayoutReportSource(provider integrations.Provider, apiKey string) (banking.PayoutReportSource, error) {
	switch provider {
	case integrations.ProviderStripe:
		return p.Stripe.NewPayoutReportSource(apiKey), nil
	case integrations.ProviderRevolut:
		return revolut.NewPayoutReports(revolut.Config{APIKey: apiKey}), nil
	}
	return nil, banking.ErrPayoutSyncProvider
}

// PayoutSyncs is the production wiring: the API and the scheduler's job
// build it here, reading reports with the same bank service as an upload.
func PayoutSyncs(db *gorm.DB, outbox eventrecord.Enqueuer, svc *appbanking.Service, encryptionSecret string) *appbanking.PayoutSyncs {
	return appbanking.NewPayoutSyncs(db, repositories.NewBankingRepo(db), repositories.NewBankingRepo(db), repositories.NewConnectionRepo(db),
		PayoutSources{}, svc, encryptionSecret, outbox)
}

// WithPayoutSyncs serves the payout sync routes.
func (h *Handler) WithPayoutSyncs(s payoutSyncService) *Handler {
	h.syncs = s
	return h
}

func (h *Handler) GetPayoutSync(c *gin.Context, id string) {
	if h.syncs == nil {
		fail(c, errPayoutSyncNotWired)
		return
	}
	s, err := h.syncs.Get(c.Request.Context(), id)
	h.payoutSync(c, s, err)
}

func (h *Handler) SetPayoutSync(c *gin.Context, id string) {
	if h.syncs == nil {
		fail(c, errPayoutSyncNotWired)
		return
	}
	var in genbank.PayoutSyncInput
	if err := c.ShouldBindJSON(&in); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if in.ConnectionId == "" || in.SyncFrom.IsZero() {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", errPayoutSyncInput)
		return
	}
	s, err := h.syncs.Link(c.Request.Context(), id, in.ConnectionId, in.SyncFrom.Time)
	h.payoutSync(c, s, err)
}

func (h *Handler) DeletePayoutSync(c *gin.Context, id string) {
	if h.syncs == nil {
		fail(c, errPayoutSyncNotWired)
		return
	}
	if err := h.syncs.Unlink(c.Request.Context(), id); err != nil {
		failPayoutSync(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) RunPayoutSync(c *gin.Context, id string) {
	if h.syncs == nil {
		fail(c, errPayoutSyncNotWired)
		return
	}
	s, err := h.syncs.SyncNow(c.Request.Context(), id)
	h.payoutSync(c, s, err)
}

func (h *Handler) payoutSync(c *gin.Context, s *banking.PayoutSync, err error) {
	if err != nil {
		failPayoutSync(c, err)
		return
	}
	out := genbank.PayoutSync{AccountId: s.AccountID, ConnectionId: s.ConnectionID, SyncFrom: openapi_types.Date{Time: s.SyncFrom},
		SyncedTo: s.SyncedTo, Behind: s.Behind, Pending: s.PendingRunID != "", LastSyncedAt: s.LastSyncedAt, Failures: s.Failures,
		NextAttemptAt: s.NextAttemptAt}
	if s.LastErrorCode != "" {
		code := s.LastErrorCode
		out.LastErrorCode = &code
	}
	c.JSON(http.StatusOK, genbank.PayoutSyncResponse{Data: out})
}

func failPayoutSync(c *gin.Context, err error) {
	switch {
	case errors.Is(err, banking.ErrPayoutSyncNotFound), errors.Is(err, integrations.ErrConnectionNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	default:
		fail(c, err)
	}
}
