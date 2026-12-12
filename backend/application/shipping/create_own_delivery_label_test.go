package shipping_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

type fakeOwnLabelRenderer struct {
	got shippingDomain.OwnDeliveryLabel
	n   int
	err error
}

func (f *fakeOwnLabelRenderer) RenderOwnDeliveryLabel(l shippingDomain.OwnDeliveryLabel) ([]byte, error) {
	f.got, f.n = l, f.n+1
	return []byte("%PDF-own"), f.err
}

type fakeAddressSource struct{ sender *integrationsDomain.CarrierAddress }

func (f fakeAddressSource) Resolve(context.Context) (appshipping.ShipmentAddresses, error) {
	return appshipping.ShipmentAddresses{Sender: f.sender}, nil
}

type fakeOwnLabelPreferences struct {
	disabled []string
	err      error
}

func (f fakeOwnLabelPreferences) Get(context.Context) (*shippingDomain.ShippingPreferences, error) {
	if f.disabled == nil {
		return nil, f.err
	}
	return &shippingDomain.ShippingPreferences{DisabledProviders: f.disabled}, f.err
}

type ownLabelFixture struct {
	order     *omsDomain.SalesOrder
	existing  []shippingDomain.Shipment
	created   []*shippingDomain.Shipment
	renderer  *fakeOwnLabelRenderer
	labels    *fakeShipmentLabelRepo
	outbox    *stubOutboxRepo
	activity  *fakeRecordActivity
	methods   fakeOwnDeliveryMethods
	prefs     fakeOwnLabelPreferences
	recipient *appshipping.RecipientInput
	packages  int
	transacts int
}

func newOwnLabelFixture() *ownLabelFixture {
	return &ownLabelFixture{
		order: &omsDomain.SalesOrder{
			ID: "so-1", Number: "29371", ShippingMethod: "cb_frozen_delivery",
			Billing:       omsDomain.Address{FirstName: "Jane", LastName: "Doe", Email: "jane@example.com", Phone: "+316"},
			Shipping:      omsDomain.Address{FirstName: "Jane", LastName: "Doe", Address1: "Damrak 1", Postcode: "1012 AB", City: "Amsterdam", Country: "NL"},
			LocalDelivery: &omsDomain.LocalDelivery{Date: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), Slot: omsDomain.DeliverySlot{Start: "09:00", End: "22:00"}},
		},
		renderer: &fakeOwnLabelRenderer{}, labels: &fakeShipmentLabelRepo{}, outbox: &stubOutboxRepo{}, activity: &fakeRecordActivity{},
		methods: fakeOwnDeliveryMethods{methods: omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"}}, transacts: 1,
	}
}

func (f *ownLabelFixture) run(t *testing.T) (*shippingDomain.Shipment, error) {
	shipments := &fakeShipmentRepo{
		findBySalesOrderIDFn: func(context.Context, string) ([]shippingDomain.Shipment, error) { return f.existing, nil },
		createFn: func(_ context.Context, s *shippingDomain.Shipment) error {
			s.ID = "sh-new"
			f.created = append(f.created, s)
			return nil
		},
	}
	settings := &fakeTenantSettingsRepo{getFn: func(context.Context) (*settingsDomain.TenantSettings, error) {
		return &settingsDomain.TenantSettings{Language: "nl"}, nil
	}}
	sender := &integrationsDomain.CarrierAddress{Company: "Shop BV", Street: "Kerkstraat", Number: "2", PostalCode: "1000 AA", City: "Amsterdam"}
	uc := appshipping.NewCreateOwnDeliveryLabelUseCase(newMockGormDB(t, f.transacts), fakeOrderFinder{order: f.order}, f.methods, f.prefs, shipments, f.labels,
		fakeAddressSource{sender: sender}, settings, f.renderer, f.outbox, f.activity)
	return uc.Execute(context.Background(), appshipping.CreateOwnDeliveryLabelInput{SalesOrderID: "so-1", UserID: "user-1", Recipient: f.recipient, Packages: f.packages})
}

func TestCreateOwnDeliveryLabel_drawsAndStoresTheLabel(t *testing.T) {
	f := newOwnLabelFixture()

	got, err := f.run(t)

	require.NoError(t, err)
	l := f.renderer.got
	assert.Equal(t, "nl", l.Language)
	assert.Equal(t, "29371", l.OrderNumber)
	assert.Equal(t, "OWN29371", l.Barcode)
	assert.Equal(t, "Jane Doe", l.RecipientName)
	assert.Equal(t, []string{"", "Damrak 1", "", "1012 AB Amsterdam", "NL"}, l.RecipientLines)
	assert.Equal(t, "+316", l.RecipientPhone, "the billing phone when shipping has none")
	assert.Equal(t, "09:00", l.SlotStart)
	assert.Equal(t, 12, l.DeliveryDate.Day())
	assert.Equal(t, []string{"Shop BV", "Kerkstraat 2", "1000 AA Amsterdam"}, l.SenderLines)

	require.Len(t, f.created, 1)
	assert.Equal(t, shippingDomain.OwnDeliveryConnectionID, got.ConnectionID)
	assert.Equal(t, shippingDomain.CarrierOwnDelivery, got.Carrier)
	assert.Equal(t, "OWN29371", got.Barcode)
	assert.Equal(t, "Damrak 1", got.RecipientStreet)
	require.NotNil(t, f.labels.saved)
	assert.Equal(t, "sh-new", f.labels.saved.ShipmentID)
	assert.Equal(t, []byte("%PDF-own"), f.labels.saved.Data)
	assert.Equal(t, "application/pdf", f.labels.saved.ContentType)
	require.Len(t, f.outbox.calls, 1, "raises ShipmentCreated")
	require.Len(t, f.activity.calls, 1)
	assert.Equal(t, omsDomain.ActivityTypeShipmentCreated, f.activity.calls[0].ActivityType)
}

func TestCreateOwnDeliveryLabel_anUnbookedOwnDeliveryOrderGetsOneToo(t *testing.T) {
	f := newOwnLabelFixture()
	f.order.LocalDelivery = nil

	_, err := f.run(t)

	require.NoError(t, err)
	assert.True(t, f.renderer.got.DeliveryDate.IsZero())
}

func TestCreateOwnDeliveryLabel_anyOrderCanBePickedForOwnDelivery(t *testing.T) {
	f := newOwnLabelFixture()
	f.order.LocalDelivery, f.order.ShippingMethod = nil, "flat_rate"
	f.prefs.disabled = []string{"conn-postnl"}

	got, err := f.run(t)

	require.NoError(t, err)
	assert.Equal(t, shippingDomain.CarrierOwnDelivery, got.Carrier)
}

func TestCreateOwnDeliveryLabel_notForACarrierOrderWhenTurnedOff(t *testing.T) {
	f := newOwnLabelFixture()
	f.order.LocalDelivery, f.order.ShippingMethod = nil, "flat_rate"
	f.prefs.disabled = []string{string(shippingDomain.ProviderInternal)}

	_, err := f.run(t)

	assert.ErrorIs(t, err, shippingDomain.ErrOwnDeliveryOff)
	assert.Empty(t, f.created)
	assert.Zero(t, f.renderer.n)
}

func TestCreateOwnDeliveryLabel_aBookedDeliveryGetsItsLabelEvenWhenTurnedOff(t *testing.T) {
	f := newOwnLabelFixture()
	f.prefs.disabled = []string{string(shippingDomain.ProviderInternal)}

	_, err := f.run(t)

	require.NoError(t, err)
}

func TestCreateOwnDeliveryLabel_givesBackTheActiveLabel(t *testing.T) {
	f := newOwnLabelFixture()
	f.existing = []shippingDomain.Shipment{
		{ID: "sh-postnl", Carrier: shippingDomain.CarrierPostNL},
		{ID: "sh-own", Carrier: shippingDomain.CarrierOwnDelivery, Barcode: "OWN29371"},
	}

	got, err := f.run(t)

	require.NoError(t, err)
	assert.Equal(t, "sh-own", got.ID)
	assert.Empty(t, f.created)
	assert.Zero(t, f.renderer.n)
	assert.Empty(t, f.outbox.calls)
}

func TestCreateOwnDeliveryLabel_countsUpAfterACancelledLabel(t *testing.T) {
	f := newOwnLabelFixture()
	cancelled := time.Now()
	f.existing = []shippingDomain.Shipment{{ID: "sh-old", Carrier: shippingDomain.CarrierOwnDelivery, CancelledAt: &cancelled}}

	got, err := f.run(t)

	require.NoError(t, err)
	assert.Equal(t, "OWN29371-2", got.Barcode)
}

func TestCreateOwnDeliveryLabel_errors(t *testing.T) {
	boom := errors.New("boom")

	f := newOwnLabelFixture()
	f.methods.err, f.transacts = boom, 0
	_, err := f.run(t)
	assert.ErrorIs(t, err, boom)

	f = newOwnLabelFixture()
	f.order.LocalDelivery, f.order.ShippingMethod = nil, "flat_rate"
	f.prefs.err = boom
	_, err = f.run(t)
	assert.ErrorIs(t, err, boom)

	f = newOwnLabelFixture()
	f.renderer.err = boom
	_, err = f.run(t)
	assert.ErrorIs(t, err, boom)
	assert.Empty(t, f.created, "nothing stored without a label")
}

func confirmedRecipient() *appshipping.RecipientInput {
	return &appshipping.RecipientInput{
		Person: "J. Doe", Company: "Acme", Street: "Damrak", Number: "12", NumberSuffix: "A",
		PostalCode: "1012 AB", City: "Amsterdam", CC: "NL", Phone: "+3161",
	}
}

func TestCreateOwnDeliveryLabel_usesTheAddressStaffConfirmed(t *testing.T) {
	f := newOwnLabelFixture()
	f.recipient = confirmedRecipient()

	got, err := f.run(t)

	require.NoError(t, err)
	l := f.renderer.got
	assert.Equal(t, "J. Doe", l.RecipientName)
	assert.Equal(t, "+3161", l.RecipientPhone)
	assert.Equal(t, []string{"Acme", "Damrak 12 A", "1012 AB Amsterdam", "NL"}, l.RecipientLines)
	assert.Equal(t, "09:00", l.SlotStart, "the appointment still comes from the order")

	assert.Equal(t, "J. Doe", got.RecipientPerson)
	assert.Equal(t, "Acme", got.RecipientCompany)
	assert.Equal(t, "Damrak", got.RecipientStreet)
	assert.Equal(t, "12", got.RecipientNumber)
	assert.Equal(t, "A", got.RecipientNumberSuffix)
	assert.Equal(t, "1012 AB", got.RecipientPostalCode)
	assert.Equal(t, "Amsterdam", got.RecipientCity)
	assert.Equal(t, "NL", got.RecipientCC)
	assert.Equal(t, "jane@example.com", got.RecipientEmail, "the order's email when none was given")
	assert.Equal(t, "Damrak 1", f.order.Shipping.Address1, "the order's own address is left as it is")
}

func TestCreateOwnDeliveryLabel_aConfirmedAddressWithoutPhoneKeepsTheOrdersPhone(t *testing.T) {
	f := newOwnLabelFixture()
	f.recipient = confirmedRecipient()
	f.recipient.Phone, f.recipient.Email = "", "door@example.com"

	got, err := f.run(t)

	require.NoError(t, err)
	assert.Equal(t, "+316", f.renderer.got.RecipientPhone)
	assert.Equal(t, "door@example.com", got.RecipientEmail)
}

func TestCreateOwnDeliveryLabel_anIncompleteAddressMakesNoLabel(t *testing.T) {
	for name, blank := range map[string]func(r *appshipping.RecipientInput){
		"person": func(r *appshipping.RecipientInput) { r.Person = " " },
		"street": func(r *appshipping.RecipientInput) { r.Street = "" },
		"city":   func(r *appshipping.RecipientInput) { r.City = "" },
		"cc":     func(r *appshipping.RecipientInput) { r.CC = "" },
	} {
		t.Run(name, func(t *testing.T) {
			f := newOwnLabelFixture()
			f.recipient = confirmedRecipient()
			blank(f.recipient)
			f.transacts = 0

			_, err := f.run(t)

			assert.ErrorIs(t, err, shippingDomain.ErrMissingRecipient)
			assert.Empty(t, f.created)
			assert.Zero(t, f.renderer.n)
		})
	}
}

func TestCreateOwnDeliveryLabel_theActiveLabelComesBackWhateverAddressIsGiven(t *testing.T) {
	f := newOwnLabelFixture()
	f.recipient = confirmedRecipient()
	f.existing = []shippingDomain.Shipment{{ID: "sh-own", Carrier: shippingDomain.CarrierOwnDelivery, Barcode: "OWN29371"}}

	got, err := f.run(t)

	require.NoError(t, err)
	assert.Equal(t, "sh-own", got.ID)
	assert.Zero(t, f.renderer.n)
}

func TestCreateOwnDeliveryLabel_oneLabelPerPackage(t *testing.T) {
	f := newOwnLabelFixture()
	f.packages = 3

	_, err := f.run(t)

	require.NoError(t, err)
	assert.Equal(t, 1, f.renderer.n, "one PDF")
	assert.Equal(t, 3, f.renderer.got.Packages)
	assert.Len(t, f.created, 1, "one shipment for all packages")
}

func TestCreateOwnDeliveryLabel_onePackageWhenNoneIsGiven(t *testing.T) {
	f := newOwnLabelFixture()

	_, err := f.run(t)

	require.NoError(t, err)
	assert.Equal(t, 1, f.renderer.got.Packages)
}

func TestCreateOwnDeliveryLabel_aPackageCountOutOfRangeMakesNoLabel(t *testing.T) {
	for _, n := range []int{-1, shippingDomain.MaxOwnLabelPackages + 1} {
		f := newOwnLabelFixture()
		f.packages = n
		f.transacts = 0

		_, err := f.run(t)

		assert.ErrorIs(t, err, shippingDomain.ErrOwnLabelPackages, "packages %d", n)
		assert.Zero(t, f.renderer.n)
	}
}
