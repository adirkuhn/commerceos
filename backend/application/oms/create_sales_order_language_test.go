package oms_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	"github.com/adirkuhn/commerceos/domain/locale"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// The language an order was placed in is kept on it and named in
// oms.sales_order.created (customers read it from there); a language
// CommerceOS does not speak is kept as unknown, never guessed.
func TestCreateSalesOrder_keepsTheLanguageItWasPlacedIn(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   locale.Locale
		want string
	}{
		{"dutch", locale.Dutch, "nl"},
		{"brazilian portuguese", locale.Portuguese, "pt-BR"},
		{"unknown", "", ""},
		{"not one CommerceOS speaks", "de", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			salesOrderRepo := &stubSalesOrderRepo{}
			outbox := &eventrecordtest.Outbox{}
			uc := appoms.NewCreateSalesOrderUseCase(newMockGormDBN(t, 3), salesOrderRepo, &stubOrigins{}, &stubSalesOrderLineItemRepo{},
				&stubSalesOrderLineItemStockMovementRepo{}, &stubSKURepo{}, &stubRecordMovement{}, outbox, noVATCodes())

			_, err := uc.Execute(context.Background(), appoms.CreateSalesOrderInput{
				WarehouseID: "warehouse-1", CurrencyCode: "EUR", OccurredAt: time.Now(), Status: omsDomain.SalesOrderStatusPending,
				Language: tc.in, TotalMinorUnits: 500,
				LineItems: []appoms.CreateSalesOrderLineItemInput{{SKUID: "sku-1", Name: "Guarana 350ml", SKUCode: "GUA-350", Quantity: 1, PriceMinorUnits: 500, SubtotalMinorUnits: 500, TotalMinorUnits: 500}},
			})

			require.NoError(t, err)
			require.Len(t, salesOrderRepo.created, 1)
			assert.Equal(t, locale.Locale(tc.want), salesOrderRepo.created[0].Language)
			var data map[string]any
			for _, e := range outbox.Events {
				if e.Subject == "oms.sales_order.created" {
					data = e.Data()
				}
			}
			require.NotNil(t, data)
			assert.Equal(t, tc.want, data["language"])
		})
	}
}
