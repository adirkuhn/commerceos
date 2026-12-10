package bookkeeping

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/chartscheme"
	"github.com/adirkuhn/commerceos/domain/events"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TaxCountry is what a shop in a country can import: its VAT codes and
// the charts of accounts it can start from.
type TaxCountry struct {
	Country      string
	VATCodes     bool
	ChartSchemes []string
}

// TaxCountries lists the countries a shop can set up its tax for.
func TaxCountries() []TaxCountry {
	out := []TaxCountry{}
	for _, c := range vat.Countries() {
		tc := TaxCountry{Country: c, VATCodes: true, ChartSchemes: []string{}}
		for _, s := range chartscheme.ForCountry(c) {
			tc.ChartSchemes = append(tc.ChartSchemes, s.ID)
		}
		out = append(out, tc)
	}
	return out
}

// ImportVATCodesUseCase sets a shop's tax up for a country: it adds the
// country's VAT codes the shop does not have yet (named in the shop's
// language; codes it added itself stay) and makes it the shop's tax
// country. Importing again is harmless.
type ImportVATCodesUseCase struct {
	db       *gorm.DB
	repo     vatCodeStore
	settings settingsDomain.Repository
	outbox   eventrecord.Enqueuer
	revenue  *RevenueLinker
}

// WithRevenue links the new codes to the chart's turnover accounts.
func (uc *ImportVATCodesUseCase) WithRevenue(l *RevenueLinker) *ImportVATCodesUseCase {
	uc.revenue = l
	return uc
}

// vatCodeStore is vat.Repository plus moving the default mark
// (repositories.VATCodeRepo).
type vatCodeStore interface {
	vat.Repository
	// SetDefault makes id the shop's one default; "" leaves it without.
	SetDefault(ctx context.Context, id string) error
}

func NewImportVATCodesUseCase(db *gorm.DB, repo vatCodeStore, settings settingsDomain.Repository, outbox eventrecord.Enqueuer) *ImportVATCodesUseCase {
	return &ImportVATCodesUseCase{db: db, repo: repo, settings: settings, outbox: outbox}
}

func (uc *ImportVATCodesUseCase) Execute(ctx context.Context, country string) ([]vat.Code, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	var out []vat.Code
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		shop, err := uc.settings.Get(ctx)
		if err != nil {
			return err
		}
		seed := vat.SeedFor(country, string(shop.Language))
		if len(seed) == 0 {
			return vat.ErrUnsupportedCountry
		}
		existing, err := uc.repo.List(ctx)
		if err != nil {
			return err
		}
		if old := boxlessDefault(existing); old != nil {
			if to, ok := seedDefault(seed, existing); ok {
				if err := uc.repo.SetDefault(ctx, to); err != nil {
					return err
				}
				old.IsDefault = false
			}
		}
		missing := missingCodes(seed, existing, tenant.IDFromContext(ctx))
		if len(missing) > 0 {
			if err := uc.repo.CreateAll(ctx, missing); err != nil {
				return err
			}
			if err := uc.revenue.Link(ctx); err != nil {
				return err
			}
		}
		if shop.DefaultTaxCountry != country {
			shop.DefaultTaxCountry = country
			if err := uc.settings.Upsert(ctx, shop); err != nil {
				return err
			}
		}
		if out, err = uc.repo.List(ctx); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.VATCodesSeeded, tenant.IDFromContext(ctx),
			eventrecord.Data{"country": country, "count": len(missing)})
	})
	if err != nil {
		return nil, fmt.Errorf("importVATCodes: %w", err)
	}
	return out, nil
}

// boxlessDefault is the shop's default when it is a home sales code that
// reports to no box of the VAT return -- one an old tax-class sync left
// behind: it gives way to the country's default. nil otherwise.
func boxlessDefault(existing []vat.Code) *vat.Code {
	for i, c := range existing {
		if c.IsDefault && c.Kind == vat.Sales && c.Country == "" && len(c.Boxes) == 0 {
			return &existing[i]
		}
	}
	return nil
}

// seedDefault is the code to move the default to: the shop's own code
// with the seed default's key, or "" when the seed adds it (it comes in
// marked as the default). ok is false when the seed has no default.
func seedDefault(seed, existing []vat.Code) (string, bool) {
	for _, c := range seed {
		if !c.IsDefault {
			continue
		}
		for _, e := range existing {
			if e.Key == c.Key {
				return e.ID, true
			}
		}
		return "", true
	}
	return "", false
}

// missingCodes are the seeded codes the shop lacks, after its own; a shop
// that has a default keeps it.
func missingCodes(seed, existing []vat.Code, tenantID string) []vat.Code {
	have := map[string]bool{}
	hasDefault := false
	for _, c := range existing {
		have[c.Key] = true
		hasDefault = hasDefault || c.IsDefault
	}
	out := []vat.Code{}
	for _, c := range seed {
		if have[c.Key] {
			continue
		}
		c.TenantID = tenantID
		c.Position += len(existing)
		c.IsDefault = c.IsDefault && !hasDefault
		out = append(out, c)
	}
	return out
}
