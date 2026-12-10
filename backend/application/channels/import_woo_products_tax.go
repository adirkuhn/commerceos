package channels

import (
	"context"
	"errors"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"time"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	taxDomain "github.com/adirkuhn/commerceos/domain/tax"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// reconcileWooTaxClasses maps each distinct Woo tax_class slug found in the
// store's rate table onto one of the shop's sales VAT codes -- reusing the
// link recorded by an earlier run (or set by staff in Settings >
// Bookkeeping) when one exists. A new slug links to the active sales code
// with one of its rates (country-level rows only), and a code is added
// for it only when the shop has none at that rate. Returns early without
// touching the DB when the store reports no tax rates.
func (uc *ImportWooProductsUseCase) reconcileWooTaxClasses(ctx context.Context, wooRates []integrationsDomain.WooTaxRate) (map[string]string, error) {
	ratesByClass := make(map[string][]int)
	for _, r := range wooRates {
		if _, seen := ratesByClass[r.Class]; !seen {
			ratesByClass[r.Class] = nil
		}
		// Country-level only: a state or catch-all row says nothing about
		// the shop's own rate.
		if r.State != "" || r.Country == "" {
			continue
		}
		if bp, err := ParseWooPriceToMinorUnits(r.Rate); err == nil {
			ratesByClass[r.Class] = append(ratesByClass[r.Class], int(bp))
		}
	}
	if len(ratesByClass) == 0 {
		return map[string]string{}, nil
	}

	slugToCodeID := make(map[string]string, len(ratesByClass))
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		for slug, rates := range ratesByClass {
			id, err := uc.resolveOrLinkVATCodeForWooSlug(ctx, slug, rates)
			if err != nil {
				return err
			}
			if id != "" {
				slugToCodeID[slug] = id
			}
		}
		return nil
	})
	return slugToCodeID, err
}

// resolveOrLinkVATCodeForWooSlug returns the code linked to this Woo
// tax_class slug, linking one the first time: the shop's best active home
// sales code at one of the slug's rates (one reporting to a VAT return box
// first, see vat.SalesCodes). Only a shop with no such coded code at all
// gets a new (box-less, never default) code at the slug's first rate; a
// shop that reports VAT and lacks the rate leaves the slug unlinked, for
// staff to link under Settings. "" when the slug stays unlinked.
func (uc *ImportWooProductsUseCase) resolveOrLinkVATCodeForWooSlug(ctx context.Context, slug string, rates []int) (string, error) {
	link, err := uc.taxLinkRepo.FindByProviderAndSlug(ctx, string(integrationsDomain.ProviderWooCommerce), slug)
	if err == nil {
		return link.VATCodeID, nil
	}
	if !errors.Is(err, taxDomain.ErrExternalTaxClassLinkNotFound) {
		return "", err
	}
	if len(rates) == 0 {
		return "", nil
	}
	codes, err := uc.vatCodes.List(ctx)
	if err != nil {
		return "", err
	}
	codeID := matchingSalesCode(codes, rates)
	if codeID == "" && reportsVAT(codes) {
		return "", nil
	}
	if codeID == "" {
		code := vat.Code{
			TenantID: tenant.IDFromContext(ctx), Name: HumanizeWooTaxClassSlug(slug), Kind: vat.Sales,
			RateBasisPoints: rates[0], Boxes: []string{}, Active: true, Position: 100 + len(codes),
		}
		created := []vat.Code{code}
		if err := uc.vatCodes.CreateAll(ctx, created); err != nil {
			return "", err
		}
		codeID = created[0].ID
	}
	now := time.Now()
	newLink := taxDomain.ExternalTaxClassLink{
		TenantID: tenant.IDFromContext(ctx), Provider: string(integrationsDomain.ProviderWooCommerce),
		ExternalSlug: slug, VATCodeID: codeID, CreatedAt: now, UpdatedAt: now,
	}
	if err := uc.taxLinkRepo.Upsert(ctx, &newLink); err != nil {
		return "", err
	}
	if err := eventrecord.Record(ctx, uc.outbox, events.ChannelTaxClassImported, newLink.ID, eventrecord.Data{
		"provider": newLink.Provider, "external_slug": slug, "vat_code_id": codeID,
	}); err != nil {
		return "", err
	}
	return codeID, nil
}

// matchingSalesCode is the best active home sales code at one of rates,
// tried in their order; "" when none.
func matchingSalesCode(codes []vat.Code, rates []int) string {
	sc := vat.NewSalesCodes(codes)
	for _, r := range rates {
		if c, ok := sc.AtRate(r); ok {
			return c.ID
		}
	}
	return ""
}

// reportsVAT says whether the shop has a sales code that reports to a box
// of its VAT return: such a shop gets no code outside its return.
func reportsVAT(codes []vat.Code) bool {
	for _, c := range codes {
		if c.Kind == vat.Sales && c.Active && len(c.Boxes) > 0 {
			return true
		}
	}
	return false
}

// resolveProductVATCodeID resolves one product/variation's Woo tax_class
// slug to a VATCodeID -- first from this run's reconciled map (the common
// case), falling back to a direct link lookup for a slug the store's rate
// table didn't mention at all (a class with zero configured rates). Never
// errors: an unresolvable slug just means the SKU falls back to the
// shop's default sales code. A product's "" is the rate table's
// "standard" (wooTaxClassSlugs).
func (uc *ImportWooProductsUseCase) resolveProductVATCodeID(ctx context.Context, slugToCodeID map[string]string, slug string) *string {
	slugs := wooTaxClassSlugs(slug)
	for _, s := range slugs {
		if id, ok := slugToCodeID[s]; ok {
			return &id
		}
	}
	for _, s := range slugs {
		link, err := uc.taxLinkRepo.FindByProviderAndSlug(ctx, string(integrationsDomain.ProviderWooCommerce), s)
		if err == nil {
			id := link.VATCodeID
			return &id
		}
	}
	return nil
}
