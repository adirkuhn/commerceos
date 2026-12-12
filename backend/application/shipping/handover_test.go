package shipping_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

const handoverCourierID = "11111111-1111-1111-1111-111111111111"

type fakeHandoverReader struct {
	ready       []shippingDomain.HandoverPackage
	total       int64
	gotFilter   shippingDomain.HandoverReadyFilter
	gotLimit    int
	gotOffset   int
	byCode      map[string][]shippingDomain.HandoverPackage
	byShipments map[string]shippingDomain.HandoverPackage
	err         error
}

func (f *fakeHandoverReader) ListReady(_ context.Context, fl shippingDomain.HandoverReadyFilter, limit, offset int) ([]shippingDomain.HandoverPackage, int64, error) {
	f.gotFilter, f.gotLimit, f.gotOffset = fl, limit, offset
	return f.ready, f.total, f.err
}

func (f *fakeHandoverReader) FindByCode(_ context.Context, code string) ([]shippingDomain.HandoverPackage, error) {
	return f.byCode[code], f.err
}

func (f *fakeHandoverReader) FindByShipmentIDs(_ context.Context, ids []string) ([]shippingDomain.HandoverPackage, error) {
	var out []shippingDomain.HandoverPackage
	for _, id := range ids {
		if p, ok := f.byShipments[id]; ok {
			out = append(out, p)
		}
	}
	return out, f.err
}

type fakeHandoverRepo struct {
	created  []*shippingDomain.Handover
	stored   map[string]*shippingDomain.Handover
	listed   []shippingDomain.Handover
	gotSince time.Time
	gotFor   *shippingDomain.HandoverHandler
	err      error
}

func (f *fakeHandoverRepo) Create(_ context.Context, h *shippingDomain.Handover) error {
	if f.err != nil {
		return f.err
	}
	h.ID, h.CreatedAt = "ho-1", time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC)
	f.created = append(f.created, h)
	return nil
}

func (f *fakeHandoverRepo) Get(_ context.Context, id string) (*shippingDomain.Handover, error) {
	if h, ok := f.stored[id]; ok {
		return h, nil
	}
	return nil, shippingDomain.ErrHandoverNotFound
}

func (f *fakeHandoverRepo) ListSince(_ context.Context, since time.Time, h *shippingDomain.HandoverHandler) ([]shippingDomain.Handover, error) {
	f.gotSince, f.gotFor = since, h
	return f.listed, f.err
}

func packedPostNL(id string) shippingDomain.HandoverPackage {
	return shippingDomain.HandoverPackage{ShipmentID: "sh-" + id, SalesOrderID: "so-" + id, OrderNumber: id, Barcode: "3S" + id,
		Carrier: shippingDomain.CarrierPostNL, Packed: true}
}

func TestListHandoverReady_pagesTheHandlersPackages(t *testing.T) {
	reader := &fakeHandoverReader{ready: []shippingDomain.HandoverPackage{packedPostNL("1")}, total: 41}
	uc := appshipping.NewListHandoverReadyUseCase(newMockGormDB(t, 1), reader)

	got, err := uc.Execute(context.Background(), appshipping.ListHandoverReadyInput{Handler: "carrier:postnl", Search: " 1012 ", Page: 3, PerPage: 20})

	require.NoError(t, err)
	assert.Equal(t, int64(41), got.Total)
	assert.Len(t, got.Packages, 1)
	assert.Equal(t, shippingDomain.CarrierKeyPostNL, reader.gotFilter.Handler.Carrier)
	assert.Equal(t, "1012", reader.gotFilter.Search)
	assert.Equal(t, 20, reader.gotLimit)
	assert.Equal(t, 40, reader.gotOffset)
}

func TestListHandoverReady_rejectsAnUnknownHandler(t *testing.T) {
	uc := appshipping.NewListHandoverReadyUseCase(newMockGormDB(t, 0), &fakeHandoverReader{})
	_, err := uc.Execute(context.Background(), appshipping.ListHandoverReadyInput{Handler: "carrier:own"})
	assert.ErrorIs(t, err, shippingDomain.ErrHandoverHandlerInvalid)
}

func TestScanHandoverPackage(t *testing.T) {
	dpd := packedPostNL("2")
	dpd.Carrier = shippingDomain.CarrierDPD
	other := shippingDomain.HandoverPackage{ShipmentID: "sh-3", OrderNumber: "3", Carrier: shippingDomain.CarrierOwnDelivery, Packed: true, CourierID: "22222222-2222-2222-2222-222222222222"}
	reader := &fakeHandoverReader{byCode: map[string][]shippingDomain.HandoverPackage{
		"3S1": {packedPostNL("1")},
		"2":   {dpd},
		"3":   {other},
		"9":   {packedPostNL("9"), func() shippingDomain.HandoverPackage { p := packedPostNL("9"); p.ShipmentID = "sh-9b"; return p }()},
		"7":   {dpd, packedPostNL("7")},
	}}
	uc := appshipping.NewScanHandoverPackageUseCase(newMockGormDB(t, 6), reader)
	scan := func(handler, code string) (*shippingDomain.HandoverPackage, error) {
		return uc.Execute(context.Background(), handler, code)
	}

	got, err := scan("carrier:postnl", " 3S1 ")
	require.NoError(t, err)
	assert.Equal(t, "sh-1", got.ShipmentID)

	_, err = scan("carrier:postnl", "2")
	assert.ErrorIs(t, err, shippingDomain.ErrHandoverWrongCarrier, "a DPD label scanned for PostNL")

	_, err = scan("courier:"+handoverCourierID, "3")
	assert.ErrorIs(t, err, shippingDomain.ErrHandoverOtherCourier)

	_, err = scan("carrier:postnl", "nothing")
	assert.ErrorIs(t, err, shippingDomain.ErrHandoverPackageNotFound)

	_, err = scan("carrier:postnl", "9")
	assert.ErrorIs(t, err, shippingDomain.ErrHandoverAmbiguousCode, "two PostNL labels for one order number")

	got, err = scan("carrier:postnl", "7")
	require.NoError(t, err, "the one label of this carrier is taken")
	assert.Equal(t, "sh-7", got.ShipmentID)
}

func TestScanHandoverPackage_errors(t *testing.T) {
	uc := appshipping.NewScanHandoverPackageUseCase(newMockGormDB(t, 0), &fakeHandoverReader{})
	_, err := uc.Execute(context.Background(), "nope", "3S1")
	assert.ErrorIs(t, err, shippingDomain.ErrHandoverHandlerInvalid)
	_, err = uc.Execute(context.Background(), "carrier:postnl", "  ")
	assert.ErrorIs(t, err, shippingDomain.ErrHandoverPackageNotFound)

	boom := errors.New("db down")
	uc = appshipping.NewScanHandoverPackageUseCase(newMockGormDB(t, 1), &fakeHandoverReader{err: boom})
	_, err = uc.Execute(context.Background(), "carrier:postnl", "3S1")
	assert.ErrorIs(t, err, boom)
}

func TestConfirmHandover_storesItAndRaisesTheEvent(t *testing.T) {
	reader := &fakeHandoverReader{byShipments: map[string]shippingDomain.HandoverPackage{"sh-1": packedPostNL("1"), "sh-2": packedPostNL("2")}}
	repo := &fakeHandoverRepo{}
	outbox := &stubOutboxRepo{}
	uc := appshipping.NewConfirmHandoverUseCase(newMockGormDB(t, 1), reader, repo, outbox)

	got, err := uc.Execute(context.Background(), appshipping.ConfirmHandoverInput{Handler: "carrier:postnl", ShipmentIDs: []string{"sh-1", "sh-2", "sh-1"}, UserID: "user-1"})

	require.NoError(t, err)
	assert.Equal(t, "ho-1", got.ID)
	assert.Len(t, got.Items, 2)
	assert.Equal(t, "user-1", got.CreatedBy)
	require.Len(t, outbox.calls, 1)
	assert.Equal(t, "shipping.handover.confirmed", outbox.calls[0].subject)
	var payload struct {
		EntityID string         `json:"entity_id"`
		Data     map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(outbox.calls[0].payload, &payload))
	assert.Equal(t, "ho-1", payload.EntityID)
	assert.Equal(t, "carrier:postnl", payload.Data["handler"])
	assert.Equal(t, []any{"so-1", "so-2"}, payload.Data["sales_order_ids"])
}

func TestConfirmHandover_refusesWhatMayNotGo(t *testing.T) {
	dpd := packedPostNL("2")
	dpd.Carrier = shippingDomain.CarrierDPD
	for name, tc := range map[string]struct {
		handler string
		ids     []string
		repoErr error
		want    error
	}{
		"unknown handler":   {handler: "x", ids: []string{"sh-1"}, want: shippingDomain.ErrHandoverHandlerInvalid},
		"nothing":           {handler: "carrier:postnl", want: shippingDomain.ErrHandoverEmpty},
		"no active label":   {handler: "carrier:postnl", ids: []string{"sh-gone"}, want: shippingDomain.ErrHandoverPackageNotFound},
		"another carrier":   {handler: "carrier:postnl", ids: []string{"sh-1", "sh-2"}, want: shippingDomain.ErrHandoverWrongCarrier},
		"handed over twice": {handler: "carrier:postnl", ids: []string{"sh-1"}, repoErr: shippingDomain.ErrHandoverAlreadyHandedOver, want: shippingDomain.ErrHandoverAlreadyHandedOver},
	} {
		t.Run(name, func(t *testing.T) {
			reader := &fakeHandoverReader{byShipments: map[string]shippingDomain.HandoverPackage{"sh-1": packedPostNL("1"), "sh-2": dpd}}
			outbox := &stubOutboxRepo{}
			uc := appshipping.NewConfirmHandoverUseCase(newMockGormDB(t, 1), reader, &fakeHandoverRepo{err: tc.repoErr}, outbox)

			_, err := uc.Execute(context.Background(), appshipping.ConfirmHandoverInput{Handler: tc.handler, ShipmentIDs: tc.ids, UserID: "u"})

			assert.ErrorIs(t, err, tc.want)
			assert.Empty(t, outbox.calls)
		})
	}
}

func TestListHandovers(t *testing.T) {
	since := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	repo := &fakeHandoverRepo{listed: []shippingDomain.Handover{{ID: "ho-1"}}}
	uc := appshipping.NewListHandoversUseCase(newMockGormDB(t, 2), repo)

	got, err := uc.Execute(context.Background(), since, "carrier:dpd")
	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Equal(t, since, repo.gotSince)
	require.NotNil(t, repo.gotFor)
	assert.Equal(t, shippingDomain.CarrierKeyDPD, repo.gotFor.Carrier)

	_, err = uc.Execute(context.Background(), since, "")
	require.NoError(t, err)
	assert.Nil(t, repo.gotFor, "no handler: every handler's")

	_, err = uc.Execute(context.Background(), since, "carrier:own")
	assert.ErrorIs(t, err, shippingDomain.ErrHandoverHandlerInvalid)
}

type fakeCourierAssigner struct {
	orders  []string
	courier string
	err     error
}

func (f *fakeCourierAssigner) AssignToCourier(_ context.Context, orderIDs []string, courierID string) error {
	f.orders, f.courier = orderIDs, courierID
	return f.err
}

type fakeOrderShipper struct {
	shipped []string
	err     error
}

func (f *fakeOrderShipper) MarkShipped(_ context.Context, orderID string) error {
	f.shipped = append(f.shipped, orderID)
	return f.err
}

func handoverTo(handler string) *shippingDomain.Handover {
	h, _ := shippingDomain.ParseHandoverHandler(handler)
	return &shippingDomain.Handover{ID: "ho-1", Handler: h, Items: []shippingDomain.HandoverItem{{SalesOrderID: "so-1"}, {SalesOrderID: "so-2"}}}
}

func TestApplyHandover_courierGetsTheOrdersAndTheyShip(t *testing.T) {
	repo := &fakeHandoverRepo{stored: map[string]*shippingDomain.Handover{"ho-1": handoverTo("courier:" + handoverCourierID)}}
	assigner, shipper := &fakeCourierAssigner{}, &fakeOrderShipper{}
	uc := appshipping.NewApplyHandoverUseCase(newMockGormDB(t, 1), repo, assigner, shipper)

	require.NoError(t, uc.Execute(context.Background(), "ho-1"))

	assert.Equal(t, []string{"so-1", "so-2"}, assigner.orders)
	assert.Equal(t, handoverCourierID, assigner.courier)
	assert.Equal(t, []string{"so-1", "so-2"}, shipper.shipped)
}

func TestApplyHandover_aCarrierOnlyShips(t *testing.T) {
	repo := &fakeHandoverRepo{stored: map[string]*shippingDomain.Handover{"ho-1": handoverTo("carrier:dpd")}}
	assigner, shipper := &fakeCourierAssigner{}, &fakeOrderShipper{}
	uc := appshipping.NewApplyHandoverUseCase(newMockGormDB(t, 1), repo, assigner, shipper)

	require.NoError(t, uc.Execute(context.Background(), "ho-1"))

	assert.Nil(t, assigner.orders)
	assert.Equal(t, []string{"so-1", "so-2"}, shipper.shipped)
}

func TestApplyHandover_errors(t *testing.T) {
	boom := errors.New("boom")
	uc := appshipping.NewApplyHandoverUseCase(newMockGormDB(t, 1), &fakeHandoverRepo{}, &fakeCourierAssigner{}, &fakeOrderShipper{})
	assert.ErrorIs(t, uc.Execute(context.Background(), "ho-x"), shippingDomain.ErrHandoverNotFound)

	repo := &fakeHandoverRepo{stored: map[string]*shippingDomain.Handover{"ho-1": handoverTo("courier:" + handoverCourierID)}}
	shipper := &fakeOrderShipper{}
	uc = appshipping.NewApplyHandoverUseCase(newMockGormDB(t, 1), repo, &fakeCourierAssigner{err: boom}, shipper)
	assert.ErrorIs(t, uc.Execute(context.Background(), "ho-1"), boom)
	assert.Empty(t, shipper.shipped, "not shipped before the courier has them")

	repo = &fakeHandoverRepo{stored: map[string]*shippingDomain.Handover{"ho-1": handoverTo("carrier:dpd")}}
	uc = appshipping.NewApplyHandoverUseCase(newMockGormDB(t, 1), repo, &fakeCourierAssigner{}, &fakeOrderShipper{err: boom})
	assert.ErrorIs(t, uc.Execute(context.Background(), "ho-1"), boom)
}

func TestFulfillmentOrderShipper(t *testing.T) {
	for status, wantCalls := range map[omsDomain.SalesOrderStatus]int{
		omsDomain.SalesOrderStatusProcessing: 1,
		omsDomain.SalesOrderStatusPending:    1,
		omsDomain.SalesOrderStatusShipped:    0,
		omsDomain.SalesOrderStatusCompleted:  0,
	} {
		order := &omsDomain.SalesOrder{ID: "so-1", Status: status}
		repo := &fakeSalesOrderRepo{findByIDFn: func(context.Context, string) (*omsDomain.SalesOrder, error) { return order, nil }}
		updater := &fakeSalesOrderStatusUpdater{}

		err := appshipping.NewFulfillmentOrderShipper(newMockGormDB(t, 1), repo, updater).MarkShipped(context.Background(), "so-1")

		require.NoError(t, err)
		require.Len(t, updater.calls, wantCalls, status)
		if wantCalls == 1 {
			assert.Equal(t, omsDomain.SalesOrderStatusShipped, updater.calls[0].status)
		}
	}
}
