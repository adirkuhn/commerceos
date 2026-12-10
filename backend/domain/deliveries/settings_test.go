package deliveries

import (
	"testing"

	"github.com/stretchr/testify/assert"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func TestNewSettings_NormalizesBothLists(t *testing.T) {
	s := NewSettings("tenant-1", []string{" own_van", "cb_frozen_delivery", "own_van", ""}, []string{"cat-b", " cat-a ", "cat-b"})

	assert.Equal(t, omsDomain.OwnDeliveryMethods{"cb_frozen_delivery", "own_van"}, s.OwnDeliveryMethods)
	assert.Equal(t, []string{"cat-a", "cat-b"}, s.ColdChainCategoryIDs)
}

func TestSettings_NilIsTheEmptyDefault(t *testing.T) {
	var s *Settings

	assert.Empty(t, s.Methods(), "nothing is own delivery until the shop says so")
	assert.False(t, s.IsColdChainCategory("cat-a"))
}

func TestSettings_IsColdChainCategory(t *testing.T) {
	s := NewSettings("tenant-1", nil, []string{"cat-frozen"})

	assert.True(t, s.IsColdChainCategory("cat-frozen"))
	assert.False(t, s.IsColdChainCategory("cat-dry"))
}
