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

type setContactPreference interface {
	Execute(ctx context.Context, customerID, channel, actor string) (*customersDomain.Customer, error)
}

type listContactChanges interface {
	Execute(ctx context.Context, customerID string) ([]customersDomain.ContactChange, error)
}

// contactPreferences serves a customer's tracking choice and contact
// history (#344).
type contactPreferences struct {
	set  setContactPreference
	list listContactChanges
}

// WithContactPreferences serves the customer's contact preference and history.
func (h *Handler) WithContactPreferences(set setContactPreference, list listContactChanges) *Handler {
	h.contact = contactPreferences{set: set, list: list}
	return h
}

func (h *Handler) SetCustomerContactPreference(c *gin.Context, id gencustomers.Id) {
	var body gencustomers.ContactPreferenceInput
	if err := c.ShouldBindJSON(&body); err != nil {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "tracking_channel is required")
		return
	}
	cust, err := h.contact.set.Execute(c.Request.Context(), id, string(body.TrackingChannel), tenant.UserIDFromContext(c.Request.Context()))
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenCustomer(*cust))
}

func (h *Handler) ListCustomerContactChanges(c *gin.Context, id gencustomers.Id) {
	list, err := h.contact.list.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	out := make([]gencustomers.ContactChange, len(list))
	for i, ch := range list {
		out[i] = gencustomers.ContactChange{Id: ch.ID, Field: gencustomers.ContactChangeField(ch.Field), OldValue: ch.OldValue,
			NewValue: ch.NewValue, Actor: ch.Actor, CreatedAt: ch.CreatedAt}
	}
	middleware.OK(c, out)
}
