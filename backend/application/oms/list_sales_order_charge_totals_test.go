package oms_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func TestListSalesOrderChargeTotals_readsThePageAtOnce(t *testing.T) {
	lines := &stubSalesOrderLineItemRepo{charges: []omsDomain.SalesOrderLineItem{
		{Kind: omsDomain.LineKindShipping, TotalMinorUnits: 495}, {Kind: omsDomain.LineKindFee, Name: "Packaging", TotalMinorUnits: 150},
	}}

	got, err := appoms.NewListSalesOrderChargeTotalsUseCase(newMockGormDBN(t, 1), lines).Execute(context.Background(), []string{"so-1"})

	require.NoError(t, err)
	assert.Equal(t, map[string]omsDomain.ChargeTotals{"so-1": {ShippingMinorUnits: 495, FeeLabel: "Packaging", FeeMinorUnits: 150}}, got)
}

func TestListSalesOrderChargeTotals_noOrdersReadsNothing(t *testing.T) {
	got, err := appoms.NewListSalesOrderChargeTotalsUseCase(nil, &stubSalesOrderLineItemRepo{}).Execute(context.Background(), nil)

	require.NoError(t, err)
	assert.Empty(t, got)
}
