package pms

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/dedupe"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// SKUFinder finds, for a batch of SKUs a source is about to store, those
// already stored from any source (pmsDomain.MatchExistingSKUs): one read
// of the batch's keys. It runs in the caller's tenant transaction.
type SKUFinder struct {
	Store pmsDomain.SKUDedupeStore
}

var _ dedupe.Finder[pmsDomain.SKUCandidate] = SKUFinder{}

func (f SKUFinder) FindExisting(ctx context.Context, in []pmsDomain.SKUCandidate) ([]dedupe.Match, error) {
	codes, gtins := pmsDomain.SKUKeys(in)
	if len(codes) == 0 && len(gtins) == 0 {
		return nil, nil
	}
	stored, err := f.Store.SKUsByKeys(ctx, codes, gtins)
	if err != nil {
		return nil, err
	}
	return pmsDomain.MatchExistingSKUs(in, stored), nil
}

// ProductSummary is a product as the duplicates list shows it.
type ProductSummary struct {
	ID        string
	Name      string
	SKUCodes  []string
	Barcodes  []string
	Channels  []string
	CreatedAt time.Time
}

// ProductDuplicatePair is two products that may be one.
type ProductDuplicatePair struct {
	Keep, Drop ProductSummary
	Reasons    []string
	Strong     bool
}

// maxProductPairs caps the list: the shop merges the first ones first.
const maxProductPairs = 300

// ListProductDuplicatesUseCase lists the products that look stored twice
// (pmsDomain.SuspectedProducts); read-only. Merging is
// MergeProductsUseCase, on the shop's click.
type ListProductDuplicatesUseCase struct {
	db    *gorm.DB
	store pmsDomain.SKUDedupeStore
}

func NewListProductDuplicatesUseCase(db *gorm.DB, store pmsDomain.SKUDedupeStore) *ListProductDuplicatesUseCase {
	return &ListProductDuplicatesUseCase{db: db, store: store}
}

func (uc *ListProductDuplicatesUseCase) Execute(ctx context.Context) ([]ProductDuplicatePair, error) {
	var out []ProductDuplicatePair
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		skus, created, err := uc.store.AllSKUs(ctx)
		if err != nil {
			return err
		}
		pairs := pmsDomain.SuspectedProducts(skus, created)
		if len(pairs) > maxProductPairs {
			pairs = pairs[:maxProductPairs]
		}
		if len(pairs) == 0 {
			return nil
		}
		summaries := map[string]*ProductSummary{}
		for _, s := range skus {
			p := summaries[s.ProductID]
			if p == nil {
				p = &ProductSummary{ID: s.ProductID, Name: s.ProductName, CreatedAt: s.ProductCreatedAt}
				summaries[s.ProductID] = p
			}
			p.SKUCodes = append(p.SKUCodes, s.SKUCode)
			if s.Barcode != "" {
				p.Barcodes = append(p.Barcodes, s.Barcode)
			}
			p.Barcodes = append(p.Barcodes, s.Aliases...)
		}
		var ids []string
		seen := map[string]bool{}
		for _, p := range pairs {
			for _, id := range []string{p.KeepID, p.DropID} {
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
		channels, err := uc.store.Channels(ctx, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			summaries[id].Channels = channels[id]
		}
		out = make([]ProductDuplicatePair, len(pairs))
		for i, p := range pairs {
			out[i] = ProductDuplicatePair{Keep: *summaries[p.KeepID], Drop: *summaries[p.DropID], Reasons: p.Reasons, Strong: p.Strong}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listProductDuplicates: %w", err)
	}
	return out, nil
}

// FindSKUUseCase finds the SKU already stored, from any source, that a
// SKU about to be made is (SKUFinder), in its own tenant transaction.
type FindSKUUseCase struct {
	db    *gorm.DB
	store pmsDomain.SKUDedupeStore
}

func NewFindSKUUseCase(db *gorm.DB, store pmsDomain.SKUDedupeStore) *FindSKUUseCase {
	return &FindSKUUseCase{db: db, store: store}
}

// Execute is the stored SKU's id; found is false for none.
func (uc *FindSKUUseCase) Execute(ctx context.Context, c pmsDomain.SKUCandidate) (id string, found bool, err error) {
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		m, err := SKUFinder{Store: uc.store}.FindExisting(ctx, []pmsDomain.SKUCandidate{c})
		if err != nil || len(m) == 0 {
			return err
		}
		id, found = m[0].ID, true
		return nil
	})
	if err != nil {
		return "", false, fmt.Errorf("findSKU: %w", err)
	}
	return id, found, nil
}
