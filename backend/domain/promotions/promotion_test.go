package promotions_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/promotions"
)

func TestPromotion_IsLiveAt(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)
	for name, tc := range map[string]struct {
		p    promotions.Promotion
		want bool
	}{
		"active, open-ended":      {promotions.Promotion{Status: promotions.PromotionStatusActive, StartsAt: now}, true},
		"active, before its end":  {promotions.Promotion{Status: promotions.PromotionStatusActive, StartsAt: now.Add(-time.Hour), EndsAt: &later}, true},
		"active, at its end":      {promotions.Promotion{Status: promotions.PromotionStatusActive, StartsAt: now.Add(-2 * time.Hour), EndsAt: &now}, false},
		"active, not yet started": {promotions.Promotion{Status: promotions.PromotionStatusActive, StartsAt: later}, false},
		"draft":                   {promotions.Promotion{Status: promotions.PromotionStatusDraft, StartsAt: now}, false},
		"ended":                   {promotions.Promotion{Status: promotions.PromotionStatusEnded, StartsAt: now}, false},
	} {
		assert.Equal(t, tc.want, tc.p.IsLiveAt(now), name)
	}
}
