package customers_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
)

// replyLangs are the orders' and the shop's languages (#386).
type replyLangs struct {
	orders map[string]string // order id -> language
	latest map[string]string // customer id -> their latest order's
	shop   string
}

func (r replyLangs) OrderLanguage(_ context.Context, id string) (string, error) {
	return r.orders[id], nil
}
func (r replyLangs) LatestOrderLanguage(_ context.Context, customerID string) (string, error) {
	return r.latest[customerID], nil
}
func (r replyLangs) ShopLanguage(context.Context) (string, error) { return r.shop, nil }

func (w *phoneWorld) depsIn(t *testing.T, langs replyLangs) appcustomers.PhoneDeps {
	d := w.deps(t)
	d.Languages = langs
	return d
}

// A customer without a language who asked for the link from a Portuguese
// order is answered in Portuguese, also when the order is not their
// latest; one with a language of their own too.
func TestPhoneLink_answersInTheLanguageOfTheLinksOrder(t *testing.T) {
	for name, own := range map[string]string{"no language of their own": "", "an English customer": "en"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			w := newPhoneWorld()
			w.shop = "31201234567"
			w.customers["c-1"].Invoicing.Language = own
			langs := replyLangs{orders: map[string]string{"so-pt": "pt-BR"}, latest: map[string]string{"c-1": "nl"}, shop: "nl"}
			order := "so-pt"
			link, err := appcustomers.NewCreatePhoneLinkUseCase(w.depsIn(t, langs)).ExecuteWith(ctx, "c-1", appcustomers.PhoneLinkOptions{SalesOrderID: &order})
			require.NoError(t, err)

			reply, _, err := appcustomers.NewConfirmPhoneFromMessageUseCase(w.depsIn(t, langs)).Execute(ctx, "31612345678", link.Text)

			require.NoError(t, err)
			assert.Equal(t, customersDomain.PhoneLinkConfirmed.Text("pt-BR"), reply)
			reply, _, err = appcustomers.NewConfirmPhoneFromMessageUseCase(w.depsIn(t, langs)).Execute(ctx, "31612345678", link.Text)
			require.NoError(t, err)
			assert.Equal(t, customersDomain.PhoneLinkInvalid.Text("pt-BR"), reply, "a used link too")
		})
	}
}

// Without an order on the link: the customer's latest order's language,
// then their own, then the shop's -- never English while one is known.
func TestPhoneLink_answersWithoutAnOrderInTheNextLanguageKnown(t *testing.T) {
	for _, tc := range []struct {
		name, own string
		langs     replyLangs
		want      string
	}{
		{"the latest order's", "en", replyLangs{latest: map[string]string{"c-1": "nl"}, shop: "pt-BR"}, "nl"},
		{"the customer's", "en", replyLangs{shop: "pt-BR"}, "en"},
		{"the shop's", "", replyLangs{shop: "pt-BR"}, "pt-BR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			w := newPhoneWorld()
			w.shop = "31201234567"
			w.customers["c-1"].Invoicing.Language = tc.own
			link, err := appcustomers.NewCreatePhoneLinkUseCase(w.depsIn(t, tc.langs)).Execute(ctx, "c-1")
			require.NoError(t, err)

			reply, _, err := appcustomers.NewConfirmPhoneFromMessageUseCase(w.depsIn(t, tc.langs)).Execute(ctx, "31612345678", link.Text)

			require.NoError(t, err)
			assert.Equal(t, customersDomain.PhoneLinkConfirmed.Text(tc.want), reply)
		})
	}
}

// A token no link has names no customer: the shop's language, unless the
// number it comes from is a known customer's.
func TestPhoneLink_anUnknownTokenIsAnsweredInTheShopsOrTheSendersLanguage(t *testing.T) {
	ctx := context.Background()
	w := newPhoneWorld()
	langs := replyLangs{latest: map[string]string{"c-2": "nl"}, shop: "pt-BR"}

	reply, _, err := appcustomers.NewConfirmPhoneFromMessageUseCase(w.depsIn(t, langs)).Execute(ctx, "31611111111", "CONFIRM-ABCDEFGH")
	require.NoError(t, err)
	assert.Equal(t, customersDomain.PhoneLinkInvalid.Text("pt-BR"), reply)

	w.customers["c-2"] = &customersDomain.Customer{ID: "c-2", PhoneE164: "31622222222"}
	reply, _, err = appcustomers.NewConfirmPhoneFromMessageUseCase(w.depsIn(t, langs)).Execute(ctx, "31622222222", "CONFIRM-ABCDEFGH")
	require.NoError(t, err)
	assert.Equal(t, customersDomain.PhoneLinkInvalid.Text("nl"), reply)
}

func TestStopWhatsAppByMessage_answersInTheLatestOrdersLanguage(t *testing.T) {
	ctx := context.Background()
	w := newPhoneWorld()
	at := w.now
	w.customers["c-1"] = &customersDomain.Customer{ID: "c-1", PhoneE164: "31612345678", PhoneConfirmedAt: &at,
		TrackingChannel: customersDomain.TrackingWhatsApp}
	d := newStopDeps(t, w)
	d.Languages = replyLangs{latest: map[string]string{"c-1": "pt-BR"}, shop: "nl"}

	reply, handled, err := appcustomers.NewStopWhatsAppByMessageUseCase(d).Execute(ctx, "31612345678", "STOP")

	require.NoError(t, err)
	assert.True(t, handled)
	assert.Equal(t, customersDomain.WhatsAppStoppedText("pt-BR"), reply)
}

func TestSendPhoneCode_inTheShopsLanguageWhenNoneOtherIsKnown(t *testing.T) {
	ctx := context.Background()
	w := newPhoneWorld()
	w.customers["c-1"].Invoicing.Language = ""

	_, err := appcustomers.NewSendPhoneCodeUseCase(w.depsIn(t, replyLangs{shop: "pt-BR"})).Execute(ctx, "c-1", "+31612345678")

	require.NoError(t, err)
	require.Len(t, w.sent, 1)
	code := w.sentCode(t)
	assert.Equal(t, "31612345678: "+customersDomain.PhoneCodeText(code, "pt-BR"), w.sent[0])
}
