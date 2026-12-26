package customers

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// customerLanguages is application/customers.CustomerLanguageUseCase:
// setting many customers' language at once.
type customerLanguages interface {
	Set(ctx context.Context, ids []string, language string) ([]string, error)
}

// WithLanguages serves setting customers' language in bulk.
func (h *Handler) WithLanguages(uc customerLanguages) *Handler {
	h.languages = uc
	return h
}

func (h *Handler) SetCustomerLanguages(c *gin.Context) {
	var body gencustomers.SetCustomerLanguagesInput
	if err := c.ShouldBindJSON(&body); err != nil || len(body.CustomerIds) == 0 {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "customer_ids is required")
		return
	}
	ids := make([]string, len(body.CustomerIds))
	for i, id := range body.CustomerIds {
		ids[i] = id.String()
	}
	changed, err := h.languages.Set(c.Request.Context(), ids, string(body.Language))
	if err := mapError(c, err); err != nil {
		return
	}
	out := make([]uuid.UUID, 0, len(changed))
	for _, id := range changed {
		if u, err := uuid.Parse(id); err == nil {
			out = append(out, u)
		}
	}
	resp := gencustomers.SetCustomerLanguagesResponse{}
	resp.Data.CustomerIds = out
	middleware.OK(c, resp.Data)
}
