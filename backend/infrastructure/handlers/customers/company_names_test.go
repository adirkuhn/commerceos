package customers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	customerhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customers"
)

const (
	candidateID = "6f1c2a52-6a4e-4f39-9d55-0a7c5a3c2b11"
	otherID     = "0c6f8d2e-3b5a-4c1d-8e7f-9a0b1c2d3e4f"
)

type stubCompanyNames struct {
	candidates []customersDomain.CompanyNameCandidate
	applied    []string
	err        error
}

func (s *stubCompanyNames) Candidates(context.Context) ([]customersDomain.CompanyNameCandidate, error) {
	return s.candidates, s.err
}
func (s *stubCompanyNames) Apply(_ context.Context, ids []string) ([]customersDomain.CompanyNameCandidate, error) {
	s.applied = ids
	return s.candidates, s.err
}

func companyNamesRouter(s *stubCompanyNames) *gin.Engine {
	h := customerhandler.NewHandler(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, &stubDeleteCustomer{},
		&stubListCustomerWhatsAppMessages{}, &stubGetCustomer{}).WithCompanyNames(s)
	r := gin.New()
	gencustomers.RegisterHandlers(r.Group("/api/v1"), h)
	return r
}

func oneCandidate() *stubCompanyNames {
	return &stubCompanyNames{candidates: []customersDomain.CompanyNameCandidate{{
		ID: candidateID, Type: customersDomain.TypePrivate, ClientNumber: "7", FirstName: "Jane", LastName: "Doe",
		Email: "jane@example.com", BillingCompany: "Example BV"}}}
}

func TestListCompanyNamesFromBilling(t *testing.T) {
	w := doRequest(companyNamesRouter(oneCandidate()), http.MethodGet, "/api/v1/customers/company-names-from-billing", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body gencustomers.CompanyNameCandidateListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, *body.Data, 1)
	c := (*body.Data)[0]
	assert.Equal(t, candidateID, c.Id.String())
	assert.Equal(t, "Jane Doe", c.DisplayName)
	assert.Equal(t, gencustomers.CustomerType("private"), c.CustomerType)
	assert.Equal(t, "Example BV", c.BillingCompany)
	assert.Equal(t, "7", c.ClientNumber)
}

func TestFillCompanyNamesFromBilling(t *testing.T) {
	s := oneCandidate()
	w := doRequest(companyNamesRouter(s), http.MethodPost, "/api/v1/customers/company-names-from-billing",
		map[string]any{"customer_ids": []string{candidateID, otherID}})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{candidateID, otherID}, s.applied)
	assert.Contains(t, w.Body.String(), `"billing_company":"Example BV"`)
}

func TestFillCompanyNamesFromBilling_needsCustomers(t *testing.T) {
	s := oneCandidate()
	w := doRequest(companyNamesRouter(s), http.MethodPost, "/api/v1/customers/company-names-from-billing", map[string]any{"customer_ids": []string{}})

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	assert.Nil(t, s.applied)
}
