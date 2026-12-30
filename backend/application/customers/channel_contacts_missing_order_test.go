package customers_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
)

// shopOrders imports an order on demand (#384): on arrival it belongs to
// the customer named, and the order owners see it from then on.
type shopOrders struct {
	owners  orderOwners
	arrives map[string]string // order number -> its customer, once fetched
	asked   []string
}

func (s *shopOrders) FetchOrder(_ context.Context, number, externalOrderID string) bool {
	s.asked = append(s.asked, number+"/"+externalOrderID)
	owner, ok := s.arrives[number]
	if ok {
		s.owners[number] = owner
	}
	return ok
}

func newMissingOrderContacts(t *testing.T, txs int) (*appcustomers.ChannelContacts, *channelWorld, *shopOrders) {
	deps, w := linkDeps(t, txs)
	owners := orderOwners{"1001": "c-2", "1003": ""}
	shop := &shopOrders{owners: owners, arrives: map[string]string{"2001": "c-2", "2002": "c-3"}}
	deps.Orders, deps.MissingOrders = owners, shop
	return appcustomers.NewChannelContacts(deps), w, shop
}

// The customer asks for their link right after paying: the order is not
// here yet, so it is fetched from the shop and the link is in the answer.
func TestChannelContacts_fetchesAnOrderNotHereYetAndLinksItsCustomer(t *testing.T) {
	s, w, shop := newMissingOrderContacts(t, 2)

	link, err := s.WhatsAppLink(context.Background(), appcustomers.LinkRequest{Email: "ana@example.com", OrderNumber: "2001", ExternalOrderID: "912"})

	require.NoError(t, err)
	require.NotNil(t, link)
	assert.Equal(t, []string{"2001/912"}, shop.asked)
	assert.Equal(t, []string{"link c-2"}, w.calls)
}

func TestChannelContacts_aFetchedOrderOfAnotherEmailLinksNoOne(t *testing.T) {
	s, w, shop := newMissingOrderContacts(t, 2)

	link, err := s.WhatsAppLink(context.Background(), appcustomers.LinkRequest{Email: "ana@example.com", OrderNumber: "2002"})

	require.NoError(t, err)
	assert.Nil(t, link)
	assert.Equal(t, []string{"2002/"}, shop.asked)
	assert.Empty(t, w.calls)
}

func TestChannelContacts_asksTheShopOnlyAboutAnOrderNotHere(t *testing.T) {
	s, w, shop := newMissingOrderContacts(t, 1)

	link, err := s.WhatsAppLink(context.Background(), appcustomers.LinkRequest{Email: "ana@example.com", OrderNumber: "1001"})

	require.NoError(t, err)
	assert.NotNil(t, link)
	assert.Empty(t, shop.asked)
	assert.Equal(t, []string{"link c-2"}, w.calls)
}

func TestChannelContacts_aGuestOrderHereAsksNoShop(t *testing.T) {
	s, w, shop := newMissingOrderContacts(t, 1)

	link, err := s.WhatsAppLink(context.Background(), appcustomers.LinkRequest{Email: "ana@example.com", OrderNumber: "1003"})

	require.NoError(t, err)
	assert.Nil(t, link)
	assert.Empty(t, shop.asked)
	assert.Empty(t, w.calls)
}

func TestChannelContacts_noLinkWhenTheShopHasNoSuchOrder(t *testing.T) {
	s, w, shop := newMissingOrderContacts(t, 1)

	link, err := s.WhatsAppLink(context.Background(), appcustomers.LinkRequest{Email: "ana@example.com", OrderNumber: "9999"})

	require.NoError(t, err)
	assert.Nil(t, link)
	assert.Equal(t, []string{"9999/"}, shop.asked)
	assert.Empty(t, w.calls)
}

func TestChannelContacts_theEmailPathFetchesAMissingOrderToo(t *testing.T) {
	s, w, _ := newMissingOrderContacts(t, 2)

	require.NoError(t, s.SendWhatsAppLink(context.Background(), appcustomers.LinkRequest{Email: "ana@example.com", OrderNumber: "2001"}))

	assert.Equal(t, []string{"link c-2"}, w.calls)
	require.Len(t, w.mail, 1)
}

// #386: the link email goes in the language of the order it was asked
// for with, and the link remembers that order for the replies.
func TestChannelContacts_mailsTheLinkInTheOrdersLanguage(t *testing.T) {
	deps, w := linkDeps(t, 2)
	deps.Languages = replyLangs{orders: map[string]string{"so-1001": "pt-BR"}, shop: "nl"}
	s := appcustomers.NewChannelContacts(deps)

	require.NoError(t, s.SendWhatsAppLink(context.Background(), appcustomers.LinkRequest{Email: "ana@example.com", OrderNumber: "1001"}))

	require.Len(t, w.mail, 1)
	subject, _ := customersDomain.PhoneLinkMail("", "pt-BR")
	assert.Equal(t, subject, w.mail[0].Subject)
	assert.Equal(t, []string{"link c-2"}, w.calls)
	assert.Equal(t, []string{"so-1001"}, w.linkOrders)
}
