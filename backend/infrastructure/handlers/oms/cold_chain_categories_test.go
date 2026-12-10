package oms

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
)

type fakeDeliverySettings struct {
	s   *deliveriesDomain.Settings
	err error
}

func (f fakeDeliverySettings) Execute(context.Context) (*deliveriesDomain.Settings, error) {
	return f.s, f.err
}

func TestColdChainFromDeliveries(t *testing.T) {
	ids, err := coldChainFromDeliveries{fakeDeliverySettings{s: &deliveriesDomain.Settings{ColdChainCategoryIDs: []string{"frozen"}}}}.ColdChainCategoryIDs(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"frozen"}, ids)

	ids, err = coldChainFromDeliveries{fakeDeliverySettings{}}.ColdChainCategoryIDs(context.Background())
	require.NoError(t, err)
	assert.Empty(t, ids)

	boom := errors.New("boom")
	_, err = coldChainFromDeliveries{fakeDeliverySettings{err: boom}}.ColdChainCategoryIDs(context.Background())
	assert.ErrorIs(t, err, boom)
}
