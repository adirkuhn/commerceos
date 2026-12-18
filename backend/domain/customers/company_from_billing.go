package customers

import (
	"context"
	"strings"
)

// CompanyNameFromBilling is data.reason of the customers.customer.updated
// recorded when a customer's billing company becomes its company name.
const CompanyNameFromBilling = "from_billing_company"

// FillCompanyNameFromBilling gives a customer without a company name the
// company of its billing address (what a webshop buyer fills in at
// checkout), and tells whether it did. A company name it has is never
// replaced, and its type is never changed: a private buyer may have given
// an employer's name, so whether it is a company stays the shop's call.
func (c *Customer) FillCompanyNameFromBilling() bool {
	company := strings.TrimSpace(c.Billing.Company)
	if company == "" || strings.TrimSpace(c.CompanyName) != "" {
		return false
	}
	c.CompanyName = company
	return true
}

// CompanyNameCandidate is a customer without a company name whose billing
// address has a company: what the company-name repair would fill.
type CompanyNameCandidate struct {
	ID             string
	Type           Type
	ClientNumber   string
	FirstName      string
	LastName       string
	Email          string
	BillingCompany string
}

// CompanyNameFiller finds and fills customers' empty company names from
// their billing company, in bulk. Runs in the caller's tenant transaction.
type CompanyNameFiller interface {
	// ListCompanyNameCandidates is every customer FillCompanyNameFromBilling
	// would change, by name.
	ListCompanyNameCandidates(ctx context.Context) ([]CompanyNameCandidate, error)
	// UpdateCompanyNamesFromBilling fills those of ids that are still
	// candidates, in one statement, and returns them with the company name
	// they took (BillingCompany, trimmed).
	UpdateCompanyNamesFromBilling(ctx context.Context, ids []string) ([]CompanyNameCandidate, error)
}
