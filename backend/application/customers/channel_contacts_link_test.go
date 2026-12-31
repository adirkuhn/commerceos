package customers_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	"github.com/adirkuhn/commerceos/application/messagecenter/messagecentertest"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
)

// linkCustomers: two customers share ana@example.com (#374); the email
// lookup finds the first.
type linkCustomers map[string]*customersDomain.Customer

func (c linkCustomers) FindByEmail(_ context.Context, email string) (*customersDomain.Customer, error) {
	for _, id := range []string{"c-1", "c-2", "c-3"} {
		if x, ok := c[id]; ok && x.Email == email {
			return x, nil
		}
	}
	return nil, nil
}

func (c linkCustomers) FindByID(_ context.Context, id string) (*customersDomain.Customer, error) {
	if x, ok := c[id]; ok {
		return x, nil
	}
	return nil, customersDomain.ErrCustomerNotFound
}

// orderOwners maps an order number to its customer ("" a guest order);
// the order's id is "so-" and its number.
type orderOwners map[string]string

func (o orderOwners) OwnerOfOrder(_ context.Context, number string) (*appcustomers.OrderOwner, error) {
	id, found := o[number]
	if !found {
		return nil, nil
	}
	return &appcustomers.OrderOwner{OrderID: "so-" + number, CustomerID: id}, nil
}

func newLinkContacts(t *testing.T, txs int) (*appcustomers.ChannelContacts, *channelWorld) {
	deps, w := linkDeps(t, txs)
	return appcustomers.NewChannelContacts(deps), w
}

func linkDeps(t *testing.T, txs int) (appcustomers.ChannelContactDeps, *channelWorld) {
	w := &channelWorld{linkExpires: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)}
	customers := linkCustomers{
		"c-1": {ID: "c-1", Email: "ana@example.com"},
		"c-2": {ID: "c-2", Email: "ana@example.com"},
		"c-3": {ID: "c-3", Email: "bia@example.com"},
	}
	return appcustomers.ChannelContactDeps{
		Emails: &messagecentertest.BuiltIn{},
		DB:     newMockGormDBTxs(t, txs), Customers: customers, Orders: orderOwners{"1001": "c-2", "1002": "c-3", "1003": ""},
		Preference: setPref{w}, EmailChange: askEmail{w}, PhoneLink: makeLink{w}, Stop: stopWA{w},
		Shop: shopNumber{w}, Mail: channelMail{w},
	}, w
}

// #374: a shop's own server gets the link to redirect to; nothing is
// emailed.
func TestChannelContacts_returnsTheWhatsAppLink(t *testing.T) {
	s, w := newLinkContacts(t, 1)

	link, err := s.WhatsAppLink(context.Background(), appcustomers.LinkRequest{Email: " Ana@Example.com ", TrackingChannel: "both"})

	require.NoError(t, err)
	require.NotNil(t, link)
	assert.Equal(t, "https://wa.me/31612345678?text=CONFIRM-ABCD2345", link.URL)
	assert.Equal(t, w.linkExpires, link.ExpiresAt)
	assert.Equal(t, []string{"link c-1 both"}, w.calls)
	assert.Empty(t, w.mail)
}

// Unknown email: no link, no error (the docs say a server key learns this).
func TestChannelContacts_noLinkForAnUnknownEmail(t *testing.T) {
	s, w := newLinkContacts(t, 1)
	link, err := s.WhatsAppLink(context.Background(), appcustomers.LinkRequest{Email: "who@example.com"})
	require.NoError(t, err)
	assert.Nil(t, link)
	assert.Empty(t, w.calls)
}

// Two customers with one email: the order number names the one the
// order belongs to, and only when that customer has the email given.
func TestChannelContacts_theOrderNumberPicksTheCustomer(t *testing.T) {
	cases := map[string]struct {
		order string
		want  []string
	}{
		"the order's customer":     {"1001", []string{"link c-2"}},
		"another customer's order": {"1002", nil},
		"a guest order":            {"1003", nil},
		"an order not here (yet)":  {"9999", nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s, w := newLinkContacts(t, 1)
			link, err := s.WhatsAppLink(context.Background(), appcustomers.LinkRequest{Email: "ana@example.com", OrderNumber: tc.order})
			require.NoError(t, err)
			assert.Equal(t, tc.want, w.calls)
			assert.Equal(t, tc.want != nil, link != nil)
		})
	}
}

// The email path takes the order number too.
func TestChannelContacts_mailsTheLinkOfTheOrdersCustomer(t *testing.T) {
	s, w := newLinkContacts(t, 1)
	require.NoError(t, s.SendWhatsAppLink(context.Background(), appcustomers.LinkRequest{Email: "ana@example.com", OrderNumber: "1001", TrackingChannel: "whatsapp"}))
	assert.Equal(t, []string{"link c-2 whatsapp"}, w.calls)
	require.Len(t, w.mail, 1)
	assert.Equal(t, "c-2", w.mail[0].Kept.CustomerID)
}

func TestChannelContacts_linkRefusals(t *testing.T) {
	ctx := context.Background()
	s, _ := newLinkContacts(t, 0)
	_, err := s.WhatsAppLink(ctx, appcustomers.LinkRequest{Email: "ana@example.com", TrackingChannel: "email"})
	assert.ErrorIs(t, err, customersDomain.ErrInvalidTrackingChannel, "before looking anyone up")
	_, err = s.WhatsAppLink(ctx, appcustomers.LinkRequest{Email: "nope"})
	assert.ErrorIs(t, err, customersDomain.ErrInvalidEmail)

	for _, shopErr := range []error{customersDomain.ErrWhatsAppShopNumberMissing, customersDomain.ErrWhatsAppNotConnected} {
		s, w := newLinkContacts(t, 0)
		w.shopErr = shopErr
		_, err := s.WhatsAppLink(ctx, appcustomers.LinkRequest{Email: "ana@example.com"})
		assert.ErrorIs(t, err, shopErr)
		assert.ErrorIs(t, s.SendWhatsAppLink(ctx, appcustomers.LinkRequest{Email: "ana@example.com"}), shopErr)
	}
}

// Too many links for one customer: a server asking for the link is told
// (it already learns the email is known); the email path says nothing.
func TestChannelContacts_linkLimit(t *testing.T) {
	ctx := context.Background()
	s, w := newLinkContacts(t, 2)
	w.fail = customersDomain.ErrPhoneLinkRateLimited

	_, err := s.WhatsAppLink(ctx, appcustomers.LinkRequest{Email: "ana@example.com"})
	assert.ErrorIs(t, err, customersDomain.ErrPhoneLinkRateLimited)
	assert.NoError(t, s.SendWhatsAppLink(ctx, appcustomers.LinkRequest{Email: "ana@example.com"}))
	assert.Empty(t, w.mail)
}
