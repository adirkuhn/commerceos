package customers_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
)

// phoneWorld is the customers, codes and WhatsApp the number use cases see.
type phoneWorld struct {
	customers map[string]*customersDomain.Customer
	codes     map[string]*customersDomain.PhoneVerification
	changes   *memContactChanges
	outbox    *eventrecordtest.Outbox
	sent      []string // "phone: text"
	connected bool
	sendErr   error
	now       time.Time
	recent    [2]int
}

func newPhoneWorld() *phoneWorld {
	return &phoneWorld{customers: map[string]*customersDomain.Customer{"c-1": {ID: "c-1", FirstName: "Ana", Invoicing: customersDomain.Invoicing{Language: "nl"}}},
		codes: map[string]*customersDomain.PhoneVerification{}, changes: &memContactChanges{}, outbox: &eventrecordtest.Outbox{},
		connected: true, now: time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)}
}

func (w *phoneWorld) FindByID(_ context.Context, id string) (*customersDomain.Customer, error) {
	c, ok := w.customers[id]
	if !ok {
		return nil, customersDomain.ErrCustomerNotFound
	}
	cp := *c
	return &cp, nil
}

func (w *phoneWorld) FindByPhoneE164(_ context.Context, phone string) (*customersDomain.Customer, error) {
	for _, c := range w.customers {
		if c.PhoneE164 == phone {
			cp := *c
			return &cp, nil
		}
	}
	return nil, nil
}

func (w *phoneWorld) Update(_ context.Context, c *customersDomain.Customer) error {
	cp := *c
	w.customers[c.ID] = &cp
	return nil
}

func (w *phoneWorld) Create(_ context.Context, v *customersDomain.PhoneVerification) error {
	v.ID = "v-1"
	cp := *v
	w.codes[v.ID] = &cp
	return nil
}


func (w *phoneWorld) Save(_ context.Context, v *customersDomain.PhoneVerification) error {
	cp := *v
	w.codes[v.ID] = &cp
	return nil
}

func (w *phoneWorld) CountSince(_ context.Context, _, _ string, _ time.Time) (int, int, error) {
	return w.recent[0], w.recent[1], nil
}

func (w *phoneWorld) Connected(context.Context) (bool, error) { return w.connected, nil }

func (w *phoneWorld) SendText(_ context.Context, phone, body string) error {
	if w.sendErr != nil {
		return w.sendErr
	}
	w.sent = append(w.sent, phone+": "+body)
	return nil
}

// verifications adapts the world to the verification repository (its
// FindByID would clash with the customers').
type verifications struct{ w *phoneWorld }

func (v verifications) Create(ctx context.Context, p *customersDomain.PhoneVerification) error {
	return v.w.Create(ctx, p)
}
func (v verifications) FindByID(_ context.Context, id string) (*customersDomain.PhoneVerification, error) {
	p := v.w.codes[id]
	if p == nil {
		return nil, customersDomain.ErrPhoneVerificationNotFound
	}
	cp := *p
	return &cp, nil
}
func (v verifications) Save(ctx context.Context, p *customersDomain.PhoneVerification) error {
	return v.w.Save(ctx, p)
}
func (v verifications) CountSince(ctx context.Context, phone, customerID string, since time.Time) (int, int, error) {
	return v.w.CountSince(ctx, phone, customerID, since)
}

func (w *phoneWorld) deps(t *testing.T) appcustomers.PhoneDeps {
	return appcustomers.PhoneDeps{DB: newMockGormDB(t), Customers: w, Verifications: verifications{w}, Changes: w.changes,
		WhatsApp: w, Outbox: w.outbox, Now: func() time.Time { return w.now }}
}

// sentCode is the code in the last WhatsApp text.
func (w *phoneWorld) sentCode(t *testing.T) string {
	t.Helper()
	require.NotEmpty(t, w.sent)
	last := w.sent[len(w.sent)-1]
	last = last[strings.Index(last, ": ")+2:]
	for i := 0; i+6 <= len(last); i++ {
		s := last[i : i+6]
		digits := true
		for _, r := range s {
			if r < '0' || r > '9' {
				digits = false
			}
		}
		if digits {
			return s
		}
	}
	t.Fatalf("no code in %q", last)
	return ""
}

// #344: a code goes by WhatsApp in the customer's language; with it the
// number becomes their confirmed number, in their history.
func TestConfirmPhone_withTheCode(t *testing.T) {
	w := newPhoneWorld()
	v, err := appcustomers.NewSendPhoneCodeUseCase(w.deps(t)).Execute(context.Background(), "c-1", "+31 6 1234 5678")
	require.NoError(t, err)
	require.Len(t, w.sent, 1)
	assert.Contains(t, w.sent[0], "31612345678: Je bevestigingscode is ")
	assert.Equal(t, "31612345678", v.PhoneE164)
	assert.Nil(t, w.customers["c-1"].PhoneConfirmedAt, "not until confirmed")

	c, err := appcustomers.NewConfirmPhoneUseCase(w.deps(t)).Execute(context.Background(), "c-1", v.ID, w.sentCode(t), "user-1")
	require.NoError(t, err)
	assert.True(t, c.PhoneConfirmed())
	assert.Equal(t, "31612345678", w.customers["c-1"].PhoneE164)
	require.Len(t, w.changes.added, 1)
	assert.Equal(t, "phone_e164", w.changes.added[0].Field)
	assert.Equal(t, "31612345678", w.changes.added[0].NewValue)
	assert.Equal(t, []string{"customers.customer.phone_code_sent", "customers.customer.phone_confirmed"}, w.outbox.Subjects())
}

func TestConfirmPhone_aWrongCodeCountsAndConfirmsNothing(t *testing.T) {
	w := newPhoneWorld()
	v, err := appcustomers.NewSendPhoneCodeUseCase(w.deps(t)).Execute(context.Background(), "c-1", "+31612345678")
	require.NoError(t, err)
	wrong := "000000"
	if w.sentCode(t) == wrong {
		wrong = "111111"
	}
	_, err = appcustomers.NewConfirmPhoneUseCase(w.deps(t)).Execute(context.Background(), "c-1", v.ID, wrong, "user-1")
	assert.ErrorIs(t, err, customersDomain.ErrPhoneCodeWrong)
	assert.Equal(t, 1, w.codes[v.ID].Attempts, "the try is kept")
	assert.Nil(t, w.customers["c-1"].PhoneConfirmedAt)
	assert.Empty(t, w.changes.added)
}

func TestConfirmPhone_expiredAndTooManyAttempts(t *testing.T) {
	w := newPhoneWorld()
	v, err := appcustomers.NewSendPhoneCodeUseCase(w.deps(t)).Execute(context.Background(), "c-1", "+31612345678")
	require.NoError(t, err)
	code := w.sentCode(t)

	w.codes[v.ID].Attempts = customersDomain.PhoneCodeMaxAttempts
	_, err = appcustomers.NewConfirmPhoneUseCase(w.deps(t)).Execute(context.Background(), "c-1", v.ID, code, "u")
	assert.ErrorIs(t, err, customersDomain.ErrPhoneCodeTooManyAttempts)

	w.codes[v.ID].Attempts = 0
	w.now = w.now.Add(customersDomain.PhoneCodeTTL)
	_, err = appcustomers.NewConfirmPhoneUseCase(w.deps(t)).Execute(context.Background(), "c-1", v.ID, code, "u")
	assert.ErrorIs(t, err, customersDomain.ErrPhoneCodeExpired)
	assert.Nil(t, w.customers["c-1"].PhoneConfirmedAt)
}

func TestConfirmPhone_anotherCustomersCodeIsNotFound(t *testing.T) {
	w := newPhoneWorld()
	w.customers["c-2"] = &customersDomain.Customer{ID: "c-2"}
	v, err := appcustomers.NewSendPhoneCodeUseCase(w.deps(t)).Execute(context.Background(), "c-1", "+31612345678")
	require.NoError(t, err)
	_, err = appcustomers.NewConfirmPhoneUseCase(w.deps(t)).Execute(context.Background(), "c-2", v.ID, w.sentCode(t), "u")
	assert.ErrorIs(t, err, customersDomain.ErrPhoneVerificationNotFound)
}

func TestSendPhoneCode_refusals(t *testing.T) {
	ctx := context.Background()
	w := newPhoneWorld()
	w.customers["c-2"] = &customersDomain.Customer{ID: "c-2", PhoneE164: "31612345678"}
	_, err := appcustomers.NewSendPhoneCodeUseCase(w.deps(t)).Execute(ctx, "c-1", "+31612345678")
	assert.ErrorIs(t, err, customersDomain.ErrPhoneInUse, "another customer's number")
	assert.Empty(t, w.sent)

	w = newPhoneWorld()
	_, err = appcustomers.NewSendPhoneCodeUseCase(w.deps(t)).Execute(ctx, "c-1", "06 12345678")
	assert.ErrorIs(t, err, customersDomain.ErrInvalidPhone)

	w.recent = [2]int{customersDomain.PhoneCodesPerNumber, 0}
	_, err = appcustomers.NewSendPhoneCodeUseCase(w.deps(t)).Execute(ctx, "c-1", "+31612345678")
	assert.ErrorIs(t, err, customersDomain.ErrPhoneCodeRateLimited)
	assert.Empty(t, w.codes)

	w = newPhoneWorld()
	w.connected = false
	_, err = appcustomers.NewSendPhoneCodeUseCase(w.deps(t)).Execute(ctx, "c-1", "+31612345678")
	assert.ErrorIs(t, err, customersDomain.ErrWhatsAppNotConnected)
	assert.Empty(t, w.codes, "no code kept for nothing")

	w = newPhoneWorld()
	_, err = appcustomers.NewSendPhoneCodeUseCase(w.deps(t)).Execute(ctx, "nope", "+31612345678")
	assert.ErrorIs(t, err, customersDomain.ErrCustomerNotFound)

	w.sendErr = errors.New("evolution down")
	_, err = appcustomers.NewSendPhoneCodeUseCase(w.deps(t)).Execute(ctx, "c-1", "+31612345678")
	assert.ErrorIs(t, err, w.sendErr)
}

// The number was taken by another customer between the code and the confirmation.
func TestConfirmPhone_numberTakenMeanwhile(t *testing.T) {
	w := newPhoneWorld()
	v, err := appcustomers.NewSendPhoneCodeUseCase(w.deps(t)).Execute(context.Background(), "c-1", "+31612345678")
	require.NoError(t, err)
	w.customers["c-2"] = &customersDomain.Customer{ID: "c-2", PhoneE164: "31612345678"}
	_, err = appcustomers.NewConfirmPhoneUseCase(w.deps(t)).Execute(context.Background(), "c-1", v.ID, w.sentCode(t), "u")
	assert.ErrorIs(t, err, customersDomain.ErrPhoneInUse)
	assert.Nil(t, w.customers["c-1"].PhoneConfirmedAt)
}

func TestStopWhatsApp(t *testing.T) {
	w := newPhoneWorld()
	at := w.now
	w.customers["c-1"] = &customersDomain.Customer{ID: "c-1", PhoneE164: "31612345678", PhoneConfirmedAt: &at, TrackingChannel: customersDomain.TrackingBoth}

	c, err := appcustomers.NewStopWhatsAppUseCase(w.deps(t)).Execute(context.Background(), "c-1", "user-1")
	require.NoError(t, err)
	assert.False(t, c.PhoneConfirmed())
	assert.Equal(t, customersDomain.TrackingEmail, c.TrackingChannel)
	require.Len(t, w.changes.added, 2)
	assert.Equal(t, [2]string{"whatsapp", "stopped"}, [2]string{w.changes.added[0].Field, w.changes.added[0].NewValue})
	assert.Equal(t, [2]string{"tracking_channel", "email"}, [2]string{w.changes.added[1].Field, w.changes.added[1].NewValue})
	assert.Equal(t, []string{"customers.customer.whatsapp_stopped"}, w.outbox.Subjects())

	// Stopping again changes nothing.
	_, err = appcustomers.NewStopWhatsAppUseCase(w.deps(t)).Execute(context.Background(), "c-1", "user-1")
	require.NoError(t, err)
	assert.Len(t, w.changes.added, 2)
}
