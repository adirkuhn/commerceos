// Package deliveries is the shop's own deliveries: which orders it brings
// itself instead of a carrier, the people or companies who drive them, and
// what they are paid.
package deliveries

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// ErrSettingsForbidden: only an owner or admin changes delivery settings.
var ErrSettingsForbidden = errs.New("DELIVERY_SETTINGS_FORBIDDEN", "only an owner or admin can change the delivery settings")

// Settings is the tenant's own-delivery configuration. Nothing is assumed:
// with none saved, no shipping method is own delivery and no category is
// cold chain.
type Settings struct {
	TenantID string
	// OwnDeliveryMethods are the shipping method ids (e.g. a Woo
	// method_id) the shop delivers itself: they never get a carrier label.
	OwnDeliveryMethods omsDomain.OwnDeliveryMethods
	// ColdChainCategoryIDs are the product categories (frozen, chilled)
	// marked on the delivery list so they're packed and loaded cold.
	ColdChainCategoryIDs []string
	UpdatedAt            time.Time
}

// NewSettings normalizes both lists: trimmed, no blanks or duplicates,
// sorted.
func NewSettings(tenantID string, ownDeliveryMethods, coldChainCategoryIDs []string) Settings {
	return Settings{
		TenantID:             tenantID,
		OwnDeliveryMethods:   omsDomain.NewOwnDeliveryMethods(ownDeliveryMethods),
		ColdChainCategoryIDs: normalizeIDs(coldChainCategoryIDs),
	}
}

// Methods is the own-delivery methods; empty for nil settings.
func (s *Settings) Methods() omsDomain.OwnDeliveryMethods {
	if s == nil {
		return omsDomain.OwnDeliveryMethods{}
	}
	return s.OwnDeliveryMethods
}

// IsColdChainCategory reports whether categoryID is marked cold chain.
func (s *Settings) IsColdChainCategory(categoryID string) bool {
	return s != nil && slices.Contains(s.ColdChainCategoryIDs, categoryID)
}

func normalizeIDs(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, id := range raw {
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// SettingsRepository persists the tenant's Settings. Get returns nil, nil
// when the tenant never saved any.
type SettingsRepository interface {
	Get(ctx context.Context) (*Settings, error)
	Upsert(ctx context.Context, s *Settings) error
}
