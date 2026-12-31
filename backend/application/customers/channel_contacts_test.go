package customers_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	"github.com/adirkuhn/commerceos/application/messagecenter/messagecentertest"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

// channelWorld records what the contact API asked the use cases it
// stands on to do.
type channelWorld struct {
	calls       []string
	mail        []messaging.Message
	shopErr     error
	fail        error
	linkExpires time.Time
	linkOrders  []string // the orders links were made for
}

func (w *channelWorld) SetPref(_ context.Context, id, channel, actor string) (*customersDomain.Customer, error) {
	w.calls = append(w.calls, "tracking "+id+" "+channel+" "+actor)
	return &customersDomain.Customer{ID: id}, w.fail
}

type setPref struct{ w *channelWorld }

func (s setPref) Execute(ctx context.Context, id, channel, actor string) (*customersDomain.Customer, error) {
	return s.w.SetPref(ctx, id, channel, actor)
}

type askEmail struct{ w *channelWorld }

func (s askEmail) Execute(_ context.Context, id, email, by string) (*customersDomain.EmailChange, error) {
	s.w.calls = append(s.w.calls, "email "+id+" "+email+" "+by)
	return &customersDomain.EmailChange{}, s.w.fail
}

type makeLink struct{ w *channelWorld }

func (s makeLink) ExecuteWith(_ context.Context, id string, opts appcustomers.PhoneLinkOptions) (*appcustomers.PhoneLink, error) {
	call := "link " + id
	if opts.TrackingChannel != "" {
		call += " " + string(opts.TrackingChannel)
	}
	s.w.calls = append(s.w.calls, call)
	if opts.SalesOrderID != nil {
		s.w.linkOrders = append(s.w.linkOrders, *opts.SalesOrderID)
	}
	if s.w.fail != nil {
		return nil, s.w.fail
	}
	return &appcustomers.PhoneLink{URL: "https://wa.me/31612345678?text=CONFIRM-ABCD2345", ExpiresAt: s.w.linkExpires,
		SalesOrderID: opts.SalesOrderID}, nil
}

type stopWA struct{ w *channelWorld }

func (s stopWA) Execute(_ context.Context, id, actor string) (*customersDomain.Customer, error) {
	s.w.calls = append(s.w.calls, "stop "+id+" "+actor)
	return &customersDomain.Customer{ID: id}, s.w.fail
}

type shopNumber struct{ w *channelWorld }

func (s shopNumber) ShopNumber(context.Context) (string, error) { return "31612345678", s.w.shopErr }

type channelMail struct{ w *channelWorld }

func (m channelMail) Send(_ context.Context, msg messaging.Message) error {
	m.w.mail = append(m.w.mail, msg)
	return nil
}

func newChannelContacts(t *testing.T, found *customersDomain.Customer, txs int) (*appcustomers.ChannelContacts, *channelWorld) {
	w := &channelWorld{}
	return appcustomers.NewChannelContacts(appcustomers.ChannelContactDeps{
		Emails: &messagecentertest.BuiltIn{},
		DB:     newMockGormDBTxs(t, txs), Customers: &stubCustomerRepo{findResult: found},
		Preference: setPref{w}, EmailChange: askEmail{w}, PhoneLink: makeLink{w}, Stop: stopWA{w},
		Shop: shopNumber{w}, Mail: channelMail{w},
	}), w
}

func ana() *customersDomain.Customer {
	confirmed := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return &customersDomain.Customer{ID: "c-1", Email: "ana@example.com", PhoneE164: "+31612345678", PhoneConfirmedAt: &confirmed,
		TrackingChannel: customersDomain.TrackingWhatsApp}
}

const actor = "channel:ch-1"

func TestChannelContacts_readsAKnownCustomer(t *testing.T) {
	s, _ := newChannelContacts(t, ana(), 1)
	v, err := s.Read(context.Background(), " Ana@Example.com ")
	require.NoError(t, err)
	assert.Equal(t, appcustomers.ContactView{TrackingChannel: customersDomain.TrackingWhatsApp, WhatsAppConfirmed: true}, v)
}

// An unknown email reads, and changes, like a customer who never chose:
// the answer never tells whether the shop knows the address.
func TestChannelContacts_unknownEmailRevealsNothing(t *testing.T) {
	s, w := newChannelContacts(t, nil, 5)
	ctx := context.Background()
	v, err := s.Read(ctx, "who@example.com")
	require.NoError(t, err)
	assert.Equal(t, appcustomers.ContactView{TrackingChannel: customersDomain.TrackingEmail}, v)
	require.NoError(t, s.SetTracking(ctx, "who@example.com", "whatsapp", actor))
	require.NoError(t, s.RequestEmailChange(ctx, "who@example.com", "new@example.com", actor))
	require.NoError(t, s.SendWhatsAppLink(ctx, appcustomers.LinkRequest{Email: "who@example.com"}))
	require.NoError(t, s.StopWhatsApp(ctx, "who@example.com", actor))
	assert.Empty(t, w.calls)
	assert.Empty(t, w.mail)
}

func TestChannelContacts_changesAKnownCustomer(t *testing.T) {
	s, w := newChannelContacts(t, ana(), 3)
	ctx := context.Background()
	require.NoError(t, s.SetTracking(ctx, "ana@example.com", "email", actor))
	require.NoError(t, s.RequestEmailChange(ctx, "ana@example.com", "ana@new.example", actor))
	require.NoError(t, s.StopWhatsApp(ctx, "ana@example.com", actor))
	assert.Equal(t, []string{"tracking c-1 email " + actor, "email c-1 ana@new.example " + actor, "stop c-1 " + actor}, w.calls)
}

// The link goes to the customer's own address, never in the answer.
func TestChannelContacts_mailsTheWhatsAppLink(t *testing.T) {
	s, w := newChannelContacts(t, ana(), 1)
	require.NoError(t, s.SendWhatsAppLink(context.Background(), appcustomers.LinkRequest{Email: "ana@example.com"}))
	require.Len(t, w.mail, 1)
	assert.Equal(t, "ana@example.com", w.mail[0].To)
	assert.Equal(t, messaging.ChannelEmail, w.mail[0].Channel)
	assert.Contains(t, w.mail[0].Body, "https://wa.me/31612345678?text=CONFIRM-ABCD2345")
	assert.Equal(t, "c-1", w.mail[0].Kept.CustomerID)
	// #409: the shop's template, the link as a button the history does
	// not keep.
	assert.Contains(t, w.mail[0].HTMLBody, `href="https://wa.me/31612345678?text=CONFIRM-ABCD2345"`)
	assert.Contains(t, w.mail[0].HTMLBody, "24")
	assert.NotContains(t, w.mail[0].Kept.Body, "CONFIRM-ABCD2345")
	assert.NotEmpty(t, w.mail[0].Kept.Body)
}

// What the caller got wrong is said whether or not the email is known.
func TestChannelContacts_refusesBadInputBeforeLookingUp(t *testing.T) {
	s, w := newChannelContacts(t, nil, 0)
	ctx := context.Background()
	_, err := s.Read(ctx, "not-an-email")
	assert.ErrorIs(t, err, customersDomain.ErrInvalidEmail)
	assert.ErrorIs(t, s.SetTracking(ctx, "x@example.com", "pigeon", actor), customersDomain.ErrInvalidTrackingChannel)
	assert.ErrorIs(t, s.RequestEmailChange(ctx, "x@example.com", "nope", actor), customersDomain.ErrInvalidEmail)
	w.shopErr = customersDomain.ErrWhatsAppShopNumberMissing
	assert.ErrorIs(t, s.SendWhatsAppLink(ctx, appcustomers.LinkRequest{Email: "x@example.com"}), customersDomain.ErrWhatsAppShopNumberMissing)
}

// Asking for the address the customer already has does nothing.
func TestChannelContacts_sameEmailIsNoChange(t *testing.T) {
	s, w := newChannelContacts(t, ana(), 1)
	w.fail = customersDomain.ErrEmailUnchanged
	require.NoError(t, s.RequestEmailChange(context.Background(), "ana@example.com", "ana@example.com", actor))
}

func TestChannelContacts_passesFailuresOn(t *testing.T) {
	s, w := newChannelContacts(t, ana(), 1)
	w.fail = errors.New("db down")
	assert.ErrorContains(t, s.StopWhatsApp(context.Background(), "ana@example.com", actor), "db down")
}
