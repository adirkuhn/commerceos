package shipping_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/integrations/mocks"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/domain/tracking"
)

type readRig struct {
	shipment     shippingDomain.Shipment
	shipmentRepo *fakeShipmentRepo
	appended     int
	calls        int
	answer       integrationsDomain.TrackTraceResult
	answerErr    error
	events       memCarrierEvents
	stages       memStages
	outbox       *stubOutboxRepo
}

func (r *readRig) execute(t *testing.T, txs int) ([]tracking.Event, error) {
	t.Helper()
	r.shipmentRepo = &fakeShipmentRepo{
		findByIDFn:     func(context.Context, string) (*shippingDomain.Shipment, error) { s := r.shipment; return &s, nil },
		updateStatusFn: func(context.Context, string, int, string, string, string) error { return nil },
	}
	statusEvents := &fakeShipmentStatusEventRepo{appendFn: func(context.Context, *shippingDomain.ShipmentStatusEvent) error { r.appended++; return nil }}
	conn := &integrationsDomain.Connection{ID: "conn-1", ConsumerSecretEncrypted: encryptedFor(t, "api-key")}
	connRepo := &mocks.ConnectionRepo{FindByIDFn: func(context.Context, string) (*integrationsDomain.Connection, error) { return conn, nil }}
	client := &fakeCarrierClient{getTrackTraceFn: func(context.Context, string) (integrationsDomain.TrackTraceResult, error) {
		r.calls++
		return r.answer, r.answerErr
	}}
	uc := appshipping.NewReadCarrierEventsUseCase(newMockGormDB(t, txs), r.shipmentRepo, statusEvents, connRepo, &fakeSalesOrderRepo{},
		&fakeCarrierClientFactory{client: client}, testEncSecret, r.outbox, r.stages, r.events).
		WithClock(func() time.Time { return at0 })
	return uc.Execute(context.Background(), "s-1")
}

func newReadRig() *readRig {
	return &readRig{
		shipment: shippingDomain.Shipment{ID: "s-1", ConnectionID: "conn-1", SalesOrderID: "order-1", ExternalShipmentID: "555",
			Carrier: shippingDomain.CarrierDPD, Status: 5, StatusMain: "distribution", Barcode: "B"},
		events: memCarrierEvents{}, stages: memStages{"s-1": {shippingDomain.StageWithCarrier}}, outbox: &stubOutboxRepo{},
	}
}

// #407: opening a shipment due a read asks the carrier, keeps its events
// and shows them; the same status tells a stage an event brings (DPD 03).
func TestReadCarrierEvents_readsTheCarrierWhenDue(t *testing.T) {
	r := newReadRig()
	r.answer = integrationsDomain.TrackTraceResult{StatusCode: 5, StatusMain: "distribution", CarrierEventCode: "03",
		CarrierEvents: []tracking.Event{{Code: "03", Status: 5, At: at0}, {Code: "05", Status: 5, At: at0.Add(-15 * time.Hour)}}}

	got, err := r.execute(t, 4)

	require.NoError(t, err)
	assert.Equal(t, 1, r.calls)
	assert.Len(t, got, 2)
	assert.Equal(t, 0, r.appended, "the same status adds no status entry")
	assert.Equal(t, []time.Time{at0}, r.shipmentRepo.readAt["s-1"])
	assert.Equal(t, []string{"s-1:out_for_delivery"}, stageEvents(t, r.outbox))
}

// A changed status is applied as a poll would: recorded and told.
func TestReadCarrierEvents_appliesAChangedStatus(t *testing.T) {
	r := newReadRig()
	r.answer = integrationsDomain.TrackTraceResult{StatusCode: 7, StatusMain: "delivered", CarrierEvents: []tracking.Event{{Code: "13", Status: 7, At: at0}}}

	got, err := r.execute(t, 4)

	require.NoError(t, err)
	assert.Equal(t, 1, r.appended)
	assert.Len(t, got, 1)
	assert.Equal(t, []string{"s-1:delivered"}, stageEvents(t, r.outbox))
}

// Read just now: what is stored is shown, the carrier is not asked.
func TestReadCarrierEvents_notDueShowsWhatIsStored(t *testing.T) {
	r := newReadRig()
	recent := at0.Add(-30 * time.Second)
	r.shipment.CarrierEventsReadAt = &recent
	r.events["s-1"] = []tracking.Event{{Code: "05", Status: 5, At: at0}}

	got, err := r.execute(t, 2)

	require.NoError(t, err)
	assert.Equal(t, 0, r.calls)
	assert.Len(t, got, 1)
}

// The carrier failing never fails the opening.
func TestReadCarrierEvents_carrierFailureShowsWhatIsStored(t *testing.T) {
	r := newReadRig()
	r.answerErr = errors.New("myparcel: 503")
	r.events["s-1"] = []tracking.Event{{Code: "05", Status: 5, At: at0}}

	got, err := r.execute(t, 3)

	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Empty(t, stageEvents(t, r.outbox))
}

func TestReadCarrierEvents_unknownShipment(t *testing.T) {
	r := newReadRig()
	repo := &fakeShipmentRepo{findByIDFn: func(context.Context, string) (*shippingDomain.Shipment, error) {
		return nil, shippingDomain.ErrShipmentNotFound
	}}
	uc := appshipping.NewReadCarrierEventsUseCase(newMockGormDB(t, 1), repo, &fakeShipmentStatusEventRepo{}, &mocks.ConnectionRepo{}, &fakeSalesOrderRepo{},
		&fakeCarrierClientFactory{}, testEncSecret, r.outbox, r.stages, r.events)

	_, err := uc.Execute(context.Background(), "s-x")

	assert.ErrorIs(t, err, shippingDomain.ErrShipmentNotFound)
}
