package whatsapp_test

import (
	"time"

	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appwhatsapp "github.com/adirkuhn/commerceos/application/whatsapp"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func newDeliveryTestUseCase(t *testing.T, client *fakeEvolutionAPIClient) *appwhatsapp.NotifyShipmentDeliveryUseCase {
	t.Helper()
	return appwhatsapp.NewNotifyShipmentDeliveryUseCase(
		newMockGormDB(t, 1),
		&fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{
			"order-1": {ID: "order-1", Number: "1001", CustomerID: strPtr("cust-1")},
		}},
		&fakeCustomerRepo{byID: map[string]customersDomain.Customer{
			"cust-1": {ID: "cust-1", FirstName: "Jane", PhoneE164: "31612345678", PhoneConfirmedAt: &confirmedPhone, TrackingChannel: customersDomain.TrackingBoth},
		}},
		&fakeConnectionRepo{conns: []integrationsDomain.Connection{whatsappConnection(t)}},
		&fakeEvolutionAPIClientFactory{client: client},
		testEncryptionSecret,
	)
}

func TestNotifyShipmentDeliveryUseCase_deliveredToRecipient_sendsPlainDeliveredMessage(t *testing.T) {
	client := &fakeEvolutionAPIClient{}
	uc := newDeliveryTestUseCase(t, client)

	err := uc.Execute(context.Background(), "order-1", 7)

	require.NoError(t, err)
	assert.Equal(t, "31612345678", client.sentTo)
	assert.Contains(t, client.sentBody, "delivered!")
	assert.NotContains(t, client.sentBody, "collect point")
}

func TestNotifyShipmentDeliveryUseCase_pickedUpByRecipient_alsoPlainDeliveredMessage(t *testing.T) {
	client := &fakeEvolutionAPIClient{}
	uc := newDeliveryTestUseCase(t, client)

	err := uc.Execute(context.Background(), "order-1", 9)

	require.NoError(t, err)
	assert.NotContains(t, client.sentBody, "collect point")
}

func TestNotifyShipmentDeliveryUseCase_readyForPickup_sendsCollectPointMessage(t *testing.T) {
	client := &fakeEvolutionAPIClient{}
	uc := newDeliveryTestUseCase(t, client)

	err := uc.Execute(context.Background(), "order-1", 8)

	require.NoError(t, err)
	assert.Contains(t, client.sentBody, "collect point")
}

func TestNotifyShipmentDeliveryUseCase_atAgreedLocation_sendsCollectPointMessage(t *testing.T) {
	client := &fakeEvolutionAPIClient{}
	uc := newDeliveryTestUseCase(t, client)

	err := uc.Execute(context.Background(), "order-1", 19)

	require.NoError(t, err)
	assert.Contains(t, client.sentBody, "collect point")
}

func TestNotifyShipmentDeliveryUseCase_guestOrder_sendsNothing(t *testing.T) {
	client := &fakeEvolutionAPIClient{}
	uc := appwhatsapp.NewNotifyShipmentDeliveryUseCase(
		newMockGormDB(t, 1),
		&fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{
			"order-1": {ID: "order-1", Number: "1001", CustomerID: nil},
		}},
		&fakeCustomerRepo{},
		&fakeConnectionRepo{conns: []integrationsDomain.Connection{whatsappConnection(t)}},
		&fakeEvolutionAPIClientFactory{client: client},
		testEncryptionSecret,
	)

	err := uc.Execute(context.Background(), "order-1", 7)

	require.NoError(t, err)
	assert.Empty(t, client.sentTo)
}

// confirmedPhone is when the test customers confirmed their number (#344).
var confirmedPhone = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// #344: the delivery text goes only to a customer who wants tracking on
// WhatsApp, on a number they confirmed; the order status text only to a
// confirmed number.
func TestNotifyOnWhatsApp_followsTheCustomersChoiceAndConfirmedNumber(t *testing.T) {
	for name, c := range map[string]customersDomain.Customer{
		"email only":    {ID: "cust-1", FirstName: "Jane", PhoneE164: "31612345678", PhoneConfirmedAt: &confirmedPhone, TrackingChannel: customersDomain.TrackingEmail},
		"no choice":     {ID: "cust-1", FirstName: "Jane", PhoneE164: "31612345678", PhoneConfirmedAt: &confirmedPhone},
		"not confirmed": {ID: "cust-1", FirstName: "Jane", PhoneE164: "31612345678", TrackingChannel: customersDomain.TrackingWhatsApp},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Empty(t, deliverySentTo(t, c))
		})
	}
	assert.Equal(t, "31612345678", deliverySentTo(t, customersDomain.Customer{ID: "cust-1", FirstName: "Jane", PhoneE164: "31612345678",
		PhoneConfirmedAt: &confirmedPhone, TrackingChannel: customersDomain.TrackingWhatsApp}))
}

func deliverySentTo(t *testing.T, c customersDomain.Customer) string {
	t.Helper()
	client := &fakeEvolutionAPIClient{}
	uc := appwhatsapp.NewNotifyShipmentDeliveryUseCase(newMockGormDB(t, 1),
		&fakeSalesOrderRepo{byID: map[string]omsDomain.SalesOrder{"order-1": {ID: "order-1", Number: "1001", CustomerID: strPtr("cust-1")}}},
		&fakeCustomerRepo{byID: map[string]customersDomain.Customer{"cust-1": c}},
		&fakeConnectionRepo{conns: []integrationsDomain.Connection{whatsappConnection(t)}},
		&fakeEvolutionAPIClientFactory{client: client}, testEncryptionSecret)
	require.NoError(t, uc.Execute(context.Background(), "order-1", 7))
	return client.sentTo
}
