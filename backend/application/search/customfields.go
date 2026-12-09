package search

import (
	"context"

	"github.com/adirkuhn/commerceos/domain/customfields"
)

// CustomFieldSearcher finds the records of a kind whose text custom
// fields contain a term (customfields.Repository.SearchText).
type CustomFieldSearcher interface {
	SearchText(ctx context.Context, entity customfields.Entity, q string, limit int) ([]string, error)
}

// WithCustomFields also finds customers and suppliers by the text the
// shop filled into their custom fields.
func (uc *GlobalSearchUseCase) WithCustomFields(s CustomFieldSearcher) *GlobalSearchUseCase {
	uc.fields = s
	return uc
}

// addByCustomFields tops the customers and suppliers found up to limit
// with those found by their custom fields, in the caller's transaction.
func (uc *GlobalSearchUseCase) addByCustomFields(ctx context.Context, query string, limit int, result *GlobalSearchResult) error {
	if uc.fields == nil {
		return nil
	}
	if len(result.Customers) < limit {
		ids, err := uc.fields.SearchText(ctx, customfields.Customer, query, limit)
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, c := range result.Customers {
			have[c.ID] = true
		}
		for _, id := range ids {
			if len(result.Customers) >= limit || have[id] {
				continue
			}
			c, err := uc.customerRepo.FindByID(ctx, id)
			if err != nil {
				return err
			}
			result.Customers = append(result.Customers, *c)
			have[id] = true
		}
	}
	if len(result.Suppliers) < limit {
		ids, err := uc.fields.SearchText(ctx, customfields.Supplier, query, limit)
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, s := range result.Suppliers {
			have[s.ID] = true
		}
		for _, id := range ids {
			if len(result.Suppliers) >= limit || have[id] {
				continue
			}
			s, err := uc.supplierRepo.FindByID(ctx, id)
			if err != nil {
				return err
			}
			result.Suppliers = append(result.Suppliers, *s)
			have[id] = true
		}
	}
	return nil
}
