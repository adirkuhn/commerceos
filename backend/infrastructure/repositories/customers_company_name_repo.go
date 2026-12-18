package repositories

import (
	"context"
	"fmt"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var _ customersDomain.CompanyNameFiller = (*CustomerRepo)(nil)

// companyNameCandidateSQL is customersDomain.Customer.FillCompanyNameFromBilling
// in SQL: no company name, a billing company. The partial index
// customers_company_name_from_billing_idx covers exactly these rows.
// Tenant named as well as by RLS, so the index is used.
const companyNameCandidateSQL = "tenant_id = ? AND btrim(company_name) = '' AND btrim(billing_company) <> ''"

type companyNameCandidateRow struct {
	ID             string
	CustomerType   string
	ClientNumber   string
	FirstName      string
	LastName       string
	Email          string
	BillingCompany string
}

func (r companyNameCandidateRow) toDomain() customersDomain.CompanyNameCandidate {
	return customersDomain.CompanyNameCandidate{ID: r.ID, Type: customersDomain.Type(r.CustomerType), ClientNumber: r.ClientNumber,
		FirstName: r.FirstName, LastName: r.LastName, Email: r.Email, BillingCompany: r.BillingCompany}
}

func (r *CustomerRepo) ListCompanyNameCandidates(ctx context.Context) ([]customersDomain.CompanyNameCandidate, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []companyNameCandidateRow
	if err := tx.Raw(`SELECT id, customer_type, client_number, first_name, last_name, email, billing_company
		FROM customers WHERE `+companyNameCandidateSQL+` ORDER BY date_created DESC, id DESC`, tenant.IDFromContext(ctx)).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("customerRepo.ListCompanyNameCandidates: %w", err)
	}
	out := make([]customersDomain.CompanyNameCandidate, len(rows))
	for i, row := range rows {
		out[i] = row.toDomain()
	}
	return out, nil
}

func (r *CustomerRepo) UpdateCompanyNamesFromBilling(ctx context.Context, ids []string) ([]customersDomain.CompanyNameCandidate, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []companyNameCandidateRow
	if err := tx.Raw(`UPDATE customers SET company_name = btrim(billing_company), date_modified = now()
		WHERE id IN ? AND `+companyNameCandidateSQL+`
		RETURNING id, customer_type, client_number, first_name, last_name, email, company_name AS billing_company`,
		ids, tenant.IDFromContext(ctx)).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("customerRepo.UpdateCompanyNamesFromBilling: %w", err)
	}
	out := make([]customersDomain.CompanyNameCandidate, len(rows))
	for i, row := range rows {
		out[i] = row.toDomain()
	}
	return out, nil
}
