package customers

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// companyNames is application/customers.CompanyNamesFromBillingUseCase:
// the repair that gives customers their billing company as company name.
type companyNames interface {
	Candidates(ctx context.Context) ([]customersDomain.CompanyNameCandidate, error)
	Apply(ctx context.Context, ids []string) ([]customersDomain.CompanyNameCandidate, error)
}

// WithCompanyNames serves the company-name repair: its dry run and the fill.
func (h *Handler) WithCompanyNames(uc companyNames) *Handler {
	h.companyNames = uc
	return h
}

func (h *Handler) ListCompanyNamesFromBilling(c *gin.Context) {
	list, err := h.companyNames.Candidates(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	c.JSON(http.StatusOK, gencustomers.CompanyNameCandidateListResponse{Data: toGenCompanyNameCandidates(list)})
}

func (h *Handler) FillCompanyNamesFromBilling(c *gin.Context) {
	var body gencustomers.FillCompanyNamesInput
	if err := c.ShouldBindJSON(&body); err != nil || len(body.CustomerIds) == 0 {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "customer_ids is required")
		return
	}
	ids := make([]string, len(body.CustomerIds))
	for i, id := range body.CustomerIds {
		ids[i] = id.String()
	}
	filled, err := h.companyNames.Apply(c.Request.Context(), ids)
	if err := mapError(c, err); err != nil {
		return
	}
	c.JSON(http.StatusOK, gencustomers.CompanyNameCandidateListResponse{Data: toGenCompanyNameCandidates(filled)})
}

func toGenCompanyNameCandidates(list []customersDomain.CompanyNameCandidate) *[]gencustomers.CompanyNameCandidate {
	out := make([]gencustomers.CompanyNameCandidate, len(list))
	for i, cand := range list {
		id, _ := uuid.Parse(cand.ID)
		cust := customersDomain.Customer{Type: cand.Type, FirstName: cand.FirstName, LastName: cand.LastName, Email: cand.Email,
			Billing: customersDomain.Address{Company: cand.BillingCompany}}
		out[i] = gencustomers.CompanyNameCandidate{Id: id, CustomerType: gencustomers.CustomerType(cust.TypeOrPrivate()),
			ClientNumber: cand.ClientNumber, DisplayName: cust.DisplayName(), Email: cand.Email, BillingCompany: cand.BillingCompany}
	}
	return &out
}
