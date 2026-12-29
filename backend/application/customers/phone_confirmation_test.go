package customers_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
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
	shop      string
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
	v.ID = fmt.Sprintf("v-%d", len(w.codes)+1)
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
		WhatsApp: w, Shop: w, Outbox: w.outbox, Now: func() time.Time { return w.now }}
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

func (w *phoneWorld) ShopNumber(context.Context) (string, error) {
	if w.shop == "" {
		return "", customersDomain.ErrWhatsAppShopNumberMissing
	}
	return w.shop, nil
}

func (v verifications) CountLinksSince(_ context.Context, customerID string, since time.Time) (int, error) {
	n := 0
	for _, p := range v.w.codes {
		if p.Method == customersDomain.MethodLink && p.CustomerID == customerID && !p.CreatedAt.Before(since) {
			n++
		}
	}
	return n, nil
}

func (v verifications) FindLink(_ context.Context, hash []byte) (*customersDomain.PhoneVerification, error) {
	for _, p := range v.w.codes {
		if p.Method == customersDomain.MethodLink && string(p.CodeHash) == string(hash) {
			cp := *p
			return &cp, nil
		}
	}
	return nil, customersDomain.ErrPhoneVerificationNotFound
}

// #344: the customer opens the link and sends the message: the number it
// comes from is theirs, nobody types a code.
func TestPhoneLink_confirmsTheSendersNumber(t *testing.T) {
	ctx := context.Background()
	w := newPhoneWorld()
	w.shop = "31201234567"
	link, err := appcustomers.NewCreatePhoneLinkUseCase(w.deps(t)).Execute(ctx, "c-1")
	require.NoError(t, err)
	assert.Contains(t, link.URL, "https://wa.me/31201234567?text=CONFIRM-")
	assert.Equal(t, w.now.Add(customersDomain.PhoneLinkTTL), link.ExpiresAt)

	reply, handled, err := appcustomers.NewConfirmPhoneFromMessageUseCase(w.deps(t)).Execute(ctx, "31612345678", "Oi! "+link.Text)
	require.NoError(t, err)
	assert.True(t, handled)
	assert.Contains(t, reply, "Dit nummer is bevestigd", "in the customer's language")
	assert.True(t, w.customers["c-1"].PhoneConfirmed())
	assert.Equal(t, "31612345678", w.customers["c-1"].PhoneE164)
	require.Len(t, w.changes.added, 1)
	assert.Equal(t, appcustomers.LinkActor, w.changes.added[0].Actor)
	assert.Equal(t, []string{"customers.customer.phone_link_created", "customers.customer.phone_confirmed"}, w.outbox.Subjects())

	reply, handled, err = appcustomers.NewConfirmPhoneFromMessageUseCase(w.deps(t)).Execute(ctx, "31612345678", link.Text)
	require.NoError(t, err)
	assert.True(t, handled)
	assert.Contains(t, reply, "niet meer geldig", "a used link")
}

func TestPhoneLink_refusals(t *testing.T) {
	ctx := context.Background()
	w := newPhoneWorld()
	_, err := appcustomers.NewCreatePhoneLinkUseCase(w.deps(t)).Execute(ctx, "c-1")
	assert.ErrorIs(t, err, customersDomain.ErrWhatsAppShopNumberMissing)

	_, handled, err := appcustomers.NewConfirmPhoneFromMessageUseCase(w.deps(t)).Execute(ctx, "31612345678", "Tem polvilho?")
	require.NoError(t, err)
	assert.False(t, handled, "not a confirmation: the bot answers it")

	reply, handled, err := appcustomers.NewConfirmPhoneFromMessageUseCase(w.deps(t)).Execute(ctx, "31612345678", "CONFIRM-ABCDEFGH")
	require.NoError(t, err)
	assert.True(t, handled)
	assert.Contains(t, reply, "no longer valid", "an unknown token")

	w.shop = "31201234567"
	link, err := appcustomers.NewCreatePhoneLinkUseCase(w.deps(t)).Execute(ctx, "c-1")
	require.NoError(t, err)
	w.customers["c-2"] = &customersDomain.Customer{ID: "c-2", PhoneE164: "31612345678"}
	reply, _, err = appcustomers.NewConfirmPhoneFromMessageUseCase(w.deps(t)).Execute(ctx, "31612345678", link.Text)
	require.NoError(t, err)
	assert.Contains(t, reply, "ander account", "another customer's number")
	assert.Nil(t, w.customers["c-1"].PhoneConfirmedAt)

	w.now = w.now.Add(customersDomain.PhoneLinkTTL)
	delete(w.customers, "c-2")
	reply, _, err = appcustomers.NewConfirmPhoneFromMessageUseCase(w.deps(t)).Execute(ctx, "31612345678", link.Text)
	require.NoError(t, err)
	assert.Contains(t, reply, "niet meer geldig", "expired")
	assert.Nil(t, w.customers["c-1"].PhoneConfirmedAt)
}

// #344: STOP from the customer's confirmed number stops WhatsApp.
func TestStopWhatsAppByMessage(t *testing.T) {
	ctx := context.Background()
	w := newPhoneWorld()
	at := w.now
	w.customers["c-1"] = &customersDomain.Customer{ID: "c-1", PhoneE164: "31612345678", PhoneConfirmedAt: &at,
		TrackingChannel: customersDomain.TrackingWhatsApp, Invoicing: customersDomain.Invoicing{Language: "pt-BR"}}

	_, handled, err := appcustomers.NewStopWhatsAppByMessageUseCase(w.deps(t)).Execute(ctx, "31612345678", "Tem polvilho?")
	require.NoError(t, err)
	assert.False(t, handled)

	_, handled, err = appcustomers.NewStopWhatsAppByMessageUseCase(w.deps(t)).Execute(ctx, "31699999999", "STOP")
	require.NoError(t, err)
	assert.False(t, handled, "no customer's number")

	reply, handled, err := appcustomers.NewStopWhatsAppByMessageUseCase(newStopDeps(t, w)).Execute(ctx, "31612345678", "stop")
	require.NoError(t, err)
	assert.True(t, handled)
	assert.Contains(t, reply, "e-mail")
	assert.False(t, w.customers["c-1"].PhoneConfirmed())
	assert.Equal(t, customersDomain.TrackingEmail, w.customers["c-1"].TrackingChannel)
	assert.Equal(t, appcustomers.LinkActor, w.changes.added[0].Actor)
}

// newStopDeps: finding the customer and stopping are two transactions.
func newStopDeps(t *testing.T, w *phoneWorld) appcustomers.PhoneDeps {
	d := w.deps(t)
	d.DB = newMockGormDBTxs(t, 2)
	return d
}

// #374: the channel a shop's site asked for is set when the number is
// confirmed, by the customer, never when the link is made.
func TestPhoneLink_setsTheTrackingChannelOnceConfirmed(t *testing.T) {
	ctx := context.Background()
	w := newPhoneWorld()
	w.shop = "31201234567"
	link, err := appcustomers.NewCreatePhoneLinkUseCase(w.deps(t)).ExecuteWith(ctx, "c-1",
		appcustomers.PhoneLinkOptions{TrackingChannel: customersDomain.TrackingBoth})
	require.NoError(t, err)
	assert.Equal(t, customersDomain.TrackingChannel(""), w.customers["c-1"].TrackingChannel, "not before confirmation")
	assert.Empty(t, w.changes.added)

	_, _, err = appcustomers.NewConfirmPhoneFromMessageUseCase(w.deps(t)).Execute(ctx, "31612345678", link.Text)
	require.NoError(t, err)

	assert.Equal(t, customersDomain.TrackingBoth, w.customers["c-1"].TrackingChannel)
	require.Len(t, w.changes.added, 2)
	assert.Equal(t, customersDomain.ContactFieldTrackingChannel, w.changes.added[1].Field)
	assert.Equal(t, "both", w.changes.added[1].NewValue)
	assert.Equal(t, appcustomers.LinkActor, w.changes.added[1].Actor)
	assert.Equal(t, []string{"customers.customer.phone_link_created", "customers.customer.phone_confirmed",
		"customers.customer.contact_preference_changed"}, w.outbox.Subjects())
}

// A link that confirms nothing (another customer's number) sets no channel.
func TestPhoneLink_noChannelWithoutConfirmation(t *testing.T) {
	ctx := context.Background()
	w := newPhoneWorld()
	w.shop = "31201234567"
	link, err := appcustomers.NewCreatePhoneLinkUseCase(w.deps(t)).ExecuteWith(ctx, "c-1",
		appcustomers.PhoneLinkOptions{TrackingChannel: customersDomain.TrackingWhatsApp})
	require.NoError(t, err)
	w.customers["c-2"] = &customersDomain.Customer{ID: "c-2", PhoneE164: "31612345678"}

	_, _, err = appcustomers.NewConfirmPhoneFromMessageUseCase(w.deps(t)).Execute(ctx, "31612345678", link.Text)
	require.NoError(t, err)

	assert.Equal(t, customersDomain.TrackingChannel(""), w.customers["c-1"].TrackingChannel)
}

func TestPhoneLink_limitsLinksPerCustomer(t *testing.T) {
	ctx := context.Background()
	w := newPhoneWorld()
	w.shop = "31201234567"
	uc := func() *appcustomers.CreatePhoneLinkUseCase { return appcustomers.NewCreatePhoneLinkUseCase(w.deps(t)) }
	for i := 0; i < customersDomain.PhoneLinksPerCustomer; i++ {
		_, err := uc().Execute(ctx, "c-1")
		require.NoError(t, err, i)
	}
	_, err := uc().Execute(ctx, "c-1")
	assert.ErrorIs(t, err, customersDomain.ErrPhoneLinkRateLimited)

	w.now = w.now.Add(customersDomain.PhoneCodeWindow + time.Minute)
	_, err = uc().Execute(ctx, "c-1")
	assert.NoError(t, err, "an hour later")
}

// The link is a one-time secret: its token is in no event.
func TestPhoneLink_tokenIsInNoEvent(t *testing.T) {
	ctx := context.Background()
	w := newPhoneWorld()
	w.shop = "31201234567"
	link, err := appcustomers.NewCreatePhoneLinkUseCase(w.deps(t)).ExecuteWith(ctx, "c-1",
		appcustomers.PhoneLinkOptions{TrackingChannel: customersDomain.TrackingBoth})
	require.NoError(t, err)
	_, _, err = appcustomers.NewConfirmPhoneFromMessageUseCase(w.deps(t)).Execute(ctx, "31612345678", link.Text)
	require.NoError(t, err)

	token := strings.TrimPrefix(link.Text, "CONFIRM-")
	for _, e := range w.outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), token, e.Subject)
	}
	for _, c := range w.changes.added {
		assert.NotContains(t, c.OldValue+c.NewValue, token)
	}
}
