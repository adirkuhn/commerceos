// Package bookkeeping holds the use cases of a shop's VAT codes and chart
// of accounts.
package bookkeeping

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// VATCodeStarter gives a shop its country's VAT codes the first time
// Invoices is turned on (settings.ModuleStarter). A shop that already has
// codes keeps them.
type VATCodeStarter struct {
	repo     vat.Repository
	settings settingsDomain.Repository
	profiles settingsDomain.CompanyProfileRepository
	outbox   eventrecord.Enqueuer
	revenue  *RevenueLinker
}

// WithRevenue links the codes to the chart's turnover accounts, for a
// chart set up before Invoices was turned on.
func (s *VATCodeStarter) WithRevenue(l *RevenueLinker) *VATCodeStarter {
	s.revenue = l
	return s
}

func NewVATCodeStarter(repo vat.Repository, settings settingsDomain.Repository, profiles settingsDomain.CompanyProfileRepository, outbox eventrecord.Enqueuer) *VATCodeStarter {
	return &VATCodeStarter{repo: repo, settings: settings, profiles: profiles, outbox: outbox}
}

// Start runs inside the module switch's transaction.
func (s *VATCodeStarter) Start(ctx context.Context) error {
	existing, err := s.repo.List(ctx)
	if err != nil {
		return fmt.Errorf("vatCodeStarter: %w", err)
	}
	if len(existing) > 0 {
		return nil
	}
	shop, err := s.settings.Get(ctx)
	if err != nil {
		return fmt.Errorf("vatCodeStarter: %w", err)
	}
	country, err := shopCountry(ctx, shop, s.profiles)
	if err != nil {
		return fmt.Errorf("vatCodeStarter: %w", err)
	}
	codes := vat.SeedFor(country, string(shop.Language))
	if len(codes) == 0 {
		return nil
	}
	tenantID := tenant.IDFromContext(ctx)
	for i := range codes {
		codes[i].TenantID = tenantID
	}
	if err := s.repo.CreateAll(ctx, codes); err != nil {
		return fmt.Errorf("vatCodeStarter: %w", err)
	}
	if err := s.revenue.Link(ctx); err != nil {
		return fmt.Errorf("vatCodeStarter: %w", err)
	}
	return eventrecord.Record(ctx, s.outbox, events.VATCodesSeeded, tenantID,
		eventrecord.Data{"country": country, "count": len(codes)})
}

// ListVATCodesUseCase lists the shop's VAT codes in their order.
type ListVATCodesUseCase struct {
	db   *gorm.DB
	repo vat.Repository
}

func NewListVATCodesUseCase(db *gorm.DB, repo vat.Repository) *ListVATCodesUseCase {
	return &ListVATCodesUseCase{db: db, repo: repo}
}

func (uc *ListVATCodesUseCase) Execute(ctx context.Context) ([]vat.Code, error) {
	var out []vat.Code
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.repo.List(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listVATCodes: %w", err)
	}
	return out, nil
}

// shopCountry is the country a shop's VAT and bookkeeping follow: its
// default tax country, else the country of its company address.
func shopCountry(ctx context.Context, shop *settingsDomain.TenantSettings, profiles settingsDomain.CompanyProfileRepository) (string, error) {
	if shop.DefaultTaxCountry != "" {
		return shop.DefaultTaxCountry, nil
	}
	p, err := profiles.Get(ctx)
	if err != nil {
		return "", err
	}
	return p.Address.Country, nil
}
