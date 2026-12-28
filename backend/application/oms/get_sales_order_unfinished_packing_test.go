package oms_test

import (
	"context"
	"errors"
	"testing"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// #337: the order page warns when the order shipped while its packing was
// still open with changes waiting, naming that packing.
func TestGetSalesOrder_namesTheUnfinishedPackingOfAShippedOrder(t *testing.T) {
	open := &omsDomain.PackingSession{ID: "ps-1", Status: omsDomain.PackingSessionStatusInProgress}
	refund := []omsDomain.PackScan{{ActionType: omsDomain.PackScanActionRefund}}
	packs := []omsDomain.PackScan{{ActionType: omsDomain.PackScanActionPack}}
	cases := []struct {
		name    string
		order   omsDomain.SalesOrder
		session *omsDomain.PackingSession
		scans   []omsDomain.PackScan
		want    *string
	}{
		{"shipped, refund waiting", omsDomain.SalesOrder{ID: "so-1", Status: omsDomain.SalesOrderStatusShipped}, open, refund, strPtr("ps-1")},
		{"shipped, packs only", omsDomain.SalesOrder{ID: "so-1", Status: omsDomain.SalesOrderStatusShipped}, open, packs, nil},
		{"shipped, no open packing", omsDomain.SalesOrder{ID: "so-1", Status: omsDomain.SalesOrderStatusShipped}, nil, nil, nil},
		{"still processing", omsDomain.SalesOrder{ID: "so-1", Status: omsDomain.SalesOrderStatusProcessing}, open, refund, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			order := c.order
			uc := appoms.NewGetSalesOrderUseCase(newMockGormDB(t), &stubSalesOrderRepo{findByIDResult: &order}, &stubSalesOrderLineItemRepo{}, &stubSalesOrderPaymentRepo{}).
				WithUnfinishedPacking(&stubPackingSessionRepo{activeResult: c.session}, &stubPackScanRepo{listBySession: c.scans})

			result, err := uc.Execute(context.Background(), "so-1")

			require.NoError(t, err)
			assert.Equal(t, c.want, result.UnfinishedPackingID)
		})
	}
}

func TestGetSalesOrder_unfinishedPackingLookupFails(t *testing.T) {
	order := omsDomain.SalesOrder{ID: "so-1", Status: omsDomain.SalesOrderStatusShipped}
	uc := appoms.NewGetSalesOrderUseCase(newMockGormDB(t), &stubSalesOrderRepo{findByIDResult: &order}, &stubSalesOrderLineItemRepo{}, &stubSalesOrderPaymentRepo{}).
		WithUnfinishedPacking(&stubPackingSessionRepo{activeErr: errors.New("db down")}, &stubPackScanRepo{})

	_, err := uc.Execute(context.Background(), "so-1")

	assert.ErrorContains(t, err, "db down")
}
