package customers

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type requestEmailChange interface {
	Execute(ctx context.Context, customerID, email, requestedBy string) (*customersDomain.EmailChange, error)
}

type decideEmailChange interface {
	Approve(ctx context.Context, customerID, changeID, actor string) (*customersDomain.EmailChange, error)
	Refuse(ctx context.Context, customerID, changeID, reason, actor string) (*customersDomain.EmailChange, error)
}

type readEmailChanges interface {
	List(ctx context.Context, customerID string) ([]customersDomain.EmailChange, error)
	Get(ctx context.Context, customerID, changeID string) (*customersDomain.EmailChange, error)
	ByID(ctx context.Context, changeID string) (*customersDomain.EmailChange, error)
}

// emailChangeUseCases ask for, decide and read email changes (#344).
type emailChangeUseCases struct {
	request requestEmailChange
	decide  decideEmailChange
	read    readEmailChanges
}

// WithEmailChanges serves customers' email change requests.
func (h *Handler) WithEmailChanges(request requestEmailChange, decide decideEmailChange, read readEmailChanges) *Handler {
	h.emailChanges = emailChangeUseCases{request: request, decide: decide, read: read}
	return h
}

func toGenEmailChange(e customersDomain.EmailChange) gencustomers.EmailChange {
	return gencustomers.EmailChange{Id: e.ID, CustomerId: e.CustomerID, OldEmail: e.OldEmail, NewEmail: e.NewEmail,
		Status: gencustomers.EmailChangeStatus(e.Status), ExpiresAt: e.ExpiresAt, RequestedBy: e.RequestedBy, ConfirmedAt: e.ConfirmedAt,
		DecidedAt: e.DecidedAt, DecidedBy: e.DecidedBy, Reason: e.Reason, CreatedAt: e.CreatedAt}
}

func (h *Handler) ListCustomerEmailChanges(c *gin.Context, id gencustomers.Id) {
	list, err := h.emailChanges.read.List(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	out := make([]gencustomers.EmailChange, len(list))
	for i, e := range list {
		out[i] = toGenEmailChange(e)
	}
	middleware.OK(c, out)
}

func (h *Handler) RequestCustomerEmailChange(c *gin.Context, id gencustomers.Id) {
	var body gencustomers.EmailChangeInput
	if err := c.ShouldBindJSON(&body); err != nil {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "email is required")
		return
	}
	e, err := h.emailChanges.request.Execute(c.Request.Context(), id, body.Email, tenant.UserIDFromContext(c.Request.Context()))
	if err := mapError(c, err); err != nil {
		return
	}
	c.JSON(http.StatusCreated, gencustomers.EmailChangeResponse{Data: toGenEmailChange(*e)})
}

func (h *Handler) GetCustomerEmailChange(c *gin.Context, id gencustomers.Id, changeID gencustomers.ChangeId) {
	e, err := h.emailChanges.read.Get(c.Request.Context(), id, changeID)
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenEmailChange(*e))
}

func (h *Handler) GetEmailChange(c *gin.Context, changeID gencustomers.ChangeId) {
	e, err := h.emailChanges.read.ByID(c.Request.Context(), changeID)
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenEmailChange(*e))
}

func (h *Handler) ApproveCustomerEmailChange(c *gin.Context, id gencustomers.Id, changeID gencustomers.ChangeId) {
	e, err := h.emailChanges.decide.Approve(c.Request.Context(), id, changeID, tenant.UserIDFromContext(c.Request.Context()))
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenEmailChange(*e))
}

func (h *Handler) RefuseCustomerEmailChange(c *gin.Context, id gencustomers.Id, changeID gencustomers.ChangeId) {
	var body gencustomers.EmailChangeRefuseInput
	if err := c.ShouldBindJSON(&body); err != nil {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "invalid body")
		return
	}
	reason := ""
	if body.Reason != nil {
		reason = *body.Reason
	}
	e, err := h.emailChanges.decide.Refuse(c.Request.Context(), id, changeID, reason, tenant.UserIDFromContext(c.Request.Context()))
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenEmailChange(*e))
}
