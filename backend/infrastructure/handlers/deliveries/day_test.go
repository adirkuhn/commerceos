package deliveries_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/deliveries"
)

const orderID = "11111111-1111-1111-1111-111111111111"

type stubListDay struct {
	got time.Time
	out *deliveriesDomain.Day
}

func (s *stubListDay) Execute(_ context.Context, date time.Time) (*deliveriesDomain.Day, error) {
	s.got = date
	return s.out, nil
}

func TestGetDeliveryDay(t *testing.T) {
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	skuID := "sku-pdq"
	o := omsDomain.SalesOrder{
		ID: orderID, Number: "1001", Status: omsDomain.SalesOrderStatusProcessing, CustomerNote: "ring twice",
		Billing:  omsDomain.Address{Phone: "+31 6 1111", Email: "ana@example.com"},
		Shipping: omsDomain.Address{FirstName: "Ana", LastName: "Silva", Address1: "Damrak 1", Postcode: "1012 LG", City: "Amsterdam", Country: "NL"},
	}
	o.BookLocalDelivery(&omsDomain.LocalDelivery{Date: day, Slot: omsDomain.DeliverySlot{Start: "09:00", End: "22:00"}})
	list := &stubListDay{out: &deliveriesDomain.Day{Date: day, Stops: []deliveriesDomain.Stop{{
		Order: o, Lines: []deliveriesDomain.StopLine{{Name: "Pão de queijo", SKUID: &skuID, SKUCode: "PDQ", Quantity: 2, ColdChain: true}},
	}}}}
	r := newRouter(t, handler.NewHandler(handler.UseCases{ListDay: list}))

	w := do(t, r, http.MethodGet, "/api/v1/deliveries/days/2026-12-12", "", true)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, day, list.got)
	var body gendeliveries.DeliveryDayResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.Stops, 1)
	s := body.Data.Stops[0]
	assert.Equal(t, "1001", s.Number)
	assert.Equal(t, "09:00", s.SlotStart)
	assert.Nil(t, s.PresenceConfirmedAt)
	assert.True(t, s.HasColdChain)
	assert.Equal(t, gendeliveries.DeliveryRecipient{
		Name: "Ana Silva", Address1: "Damrak 1", Postcode: "1012 LG", City: "Amsterdam", Country: "NL",
		Phone: "+31 6 1111", Email: "ana@example.com",
	}, s.Recipient, "no shipping phone falls back to the billing phone")
	assert.Equal(t, []gendeliveries.DeliveryStopLine{{Name: "Pão de queijo", SkuId: &skuID, SkuCode: "PDQ", Quantity: 2, ColdChain: true}}, s.Lines)
}

func TestGetDeliveryDay_InvalidDateIsBadRequest(t *testing.T) {
	list := &stubListDay{}
	r := newRouter(t, handler.NewHandler(handler.UseCases{ListDay: list}))

	w := do(t, r, http.MethodGet, "/api/v1/deliveries/days/12-12-2026", "", true)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestGetDeliveryDay_NeedsAToken(t *testing.T) {
	r := newRouter(t, handler.NewHandler(handler.UseCases{ListDay: &stubListDay{}}))

	w := do(t, r, http.MethodGet, "/api/v1/deliveries/days/2026-12-12", "", false)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}
