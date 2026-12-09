package oms_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
)

func TestListSalesOrders_passesTheDeliveryDateRangeThrough(t *testing.T) {
	repo := &stubSalesOrderRepo{}
	uc := appoms.NewListSalesOrdersUseCase(newMockGormDB(t), repo, nil)
	from := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)

	_, err := uc.Execute(context.Background(), appoms.ListSalesOrdersInput{DeliveryFrom: &from, DeliveryTo: &to})

	require.NoError(t, err)
	assert.Equal(t, &from, repo.gotListFilter.DeliveryFrom)
	assert.Equal(t, &to, repo.gotListFilter.DeliveryTo)
}
