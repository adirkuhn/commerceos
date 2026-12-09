package mbimport_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/mbimport"
)

func TestReview_Decide(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	r := mbimport.NewReview(mbimport.PartyCustomer, "mb-1", "c-1", mbimport.Party{CompanyName: "Example Bakery B.V."}, now)
	assert.True(t, r.Pending())

	assert.ErrorIs(t, r.Decide("maybe", now), mbimport.ErrBadDecision)
	require.NoError(t, r.Decide(mbimport.DecideMerge, now))
	assert.False(t, r.Pending())
	assert.Equal(t, mbimport.DecideMerge, r.Decision)
	assert.Equal(t, now, *r.DecidedAt)

	assert.ErrorIs(t, r.Decide(mbimport.DecideCreate, now), mbimport.ErrReviewDecided, "a decision is made once")
}

func TestNewReview_checks_the_kind(t *testing.T) {
	assert.True(t, mbimport.ValidPartyKind(mbimport.PartyCustomer))
	assert.True(t, mbimport.ValidPartyKind(mbimport.PartySupplier))
	assert.False(t, mbimport.ValidPartyKind("invoice"))
}
