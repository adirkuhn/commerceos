package customers

import (
	"context"
	"fmt"
	"slices"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// CompanyNamesFromBillingUseCase is the shop's repair for customers stored
// before the importer filled the company name (issue #146): customers
// without a company name whose billing address has a company. Candidates
// lists them (the dry run); Apply fills the ones the shop chose, in one
// statement, and records customers.customer.updated for each (changes:
// company_name; data: reason from_billing_company, source repair). Never
// runs on its own; the customers' type is never changed.
type CompanyNamesFromBillingUseCase struct {
	db     *gorm.DB
	filler customersDomain.CompanyNameFiller
	outbox eventrecord.Enqueuer
}

// CompanyNameRepairSource is data.source of the events Apply records.
const CompanyNameRepairSource = "repair"

func NewCompanyNamesFromBillingUseCase(db *gorm.DB, filler customersDomain.CompanyNameFiller, outbox eventrecord.Enqueuer) *CompanyNamesFromBillingUseCase {
	return &CompanyNamesFromBillingUseCase{db: db, filler: filler, outbox: outbox}
}

// Candidates is every customer Apply could fill. Changes nothing.
func (uc *CompanyNamesFromBillingUseCase) Candidates(ctx context.Context) ([]customersDomain.CompanyNameCandidate, error) {
	var out []customersDomain.CompanyNameCandidate
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.filler.ListCompanyNameCandidates(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("companyNamesFromBilling: %w", err)
	}
	return out, nil
}

// Apply fills those of ids that are still candidates (an id that is not,
// or no longer, is skipped) and returns them, BillingCompany being the
// company name each took.
func (uc *CompanyNamesFromBillingUseCase) Apply(ctx context.Context, ids []string) ([]customersDomain.CompanyNameCandidate, error) {
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(ids) == 0 {
		return nil, nil
	}
	var filled []customersDomain.CompanyNameCandidate
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if filled, err = uc.filler.UpdateCompanyNamesFromBilling(ctx, ids); err != nil {
			return err
		}
		for _, c := range filled {
			if err := eventrecord.Record(ctx, uc.outbox, events.CustomerUpdated, c.ID,
				eventrecord.NewChanges().Set("company_name", "", c.BillingCompany),
				eventrecord.Data{"reason": customersDomain.CompanyNameFromBilling, "source": CompanyNameRepairSource}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("companyNamesFromBilling: %w", err)
	}
	return filled, nil
}
