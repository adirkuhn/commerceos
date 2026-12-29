package whatsapp_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appwhatsapp "github.com/adirkuhn/commerceos/application/whatsapp"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	whatsappDomain "github.com/adirkuhn/commerceos/domain/whatsapp"
)

// fakeOrderFlow claims every message, like a half-finished cart does.
type fakeOrderFlow struct{ calls int }

func (f *fakeOrderFlow) Execute(context.Context, string, *customersDomain.Customer, string) (string, bool, error) {
	f.calls++
	return "Your cart: 1x Widget", true, nil
}

type assistantOff struct {
	client   *fakeEvolutionAPIClient
	messages *fakeMessageRepo
	lookup   *fakeProductInfoLookup
	orders   *fakeOrderFlow
	outbox   *eventrecordtest.Outbox
	uc       *appwhatsapp.HandleInboundMessageUseCase
}

// newAssistantOff is a connection with the assistant off (#379), the way
// every connection starts.
func newAssistantOff(t *testing.T, contact ...appwhatsapp.ContactMessageHandler) *assistantOff {
	conn := whatsappConnection(t)
	conn.WhatsAppAssistantEnabled = false
	conn.WhatsAppAIParsingEnabled = true // off wins over AI parsing too
	a := &assistantOff{
		client: &fakeEvolutionAPIClient{}, messages: &fakeMessageRepo{},
		lookup: &fakeProductInfoLookup{info: &appwhatsapp.ProductInfo{ProductName: "Widget", SKUCode: "ABC123", StockQuantity: 7}},
		orders: &fakeOrderFlow{}, outbox: &eventrecordtest.Outbox{},
	}
	a.uc = appwhatsapp.NewHandleInboundMessageUseCase(
		newMockGormDB(t, 2),
		&fakeConnectionRepo{conns: []integrationsDomain.Connection{conn}},
		&fakeEvolutionAPIClientFactory{client: a.client},
		testEncryptionSecret, a.lookup, &fakeCustomerRepo{}, a.orders, a.messages, nil, nil, a.outbox).
		WithContactMessages(contact...)
	return a
}

// #379: with the assistant off, an ordinary message is saved for staff to
// read and gets no answer at all, and the event counts as processed.
func TestHandleInboundMessage_assistantOff_answersNothing(t *testing.T) {
	for _, text := range []string{"where is my order?", "STOCK ABC123", "ORDER ABC123 1", "CART"} {
		t.Run(text, func(t *testing.T) {
			a := newAssistantOff(t, &fakeContactMessage{})

			err := a.uc.Execute(context.Background(), inboundEnvelope("31612345678@s.whatsapp.net", text, false))

			require.NoError(t, err, "processed: no retry")
			assert.Empty(t, a.client.sentTo, "nothing reaches the gateway")
			assert.Empty(t, a.client.sentBody)
			assert.Zero(t, a.orders.calls, "a half-finished cart does not answer either")
			require.Len(t, a.messages.created, 1, "the inbound message only, no outbound record")
			assert.Equal(t, whatsappDomain.MessageDirectionInbound, a.messages.created[0].Direction)
			assert.Equal(t, text, a.messages.created[0].Body)
		})
	}
}

// Confirming a number and STOP keep answering with the assistant off.
func TestHandleInboundMessage_assistantOff_contactMessagesStillAnswer(t *testing.T) {
	for _, c := range []struct{ text, reply string }{
		{"CONFIRM-ABCDEFGH", "Thank you! This number is confirmed"},
		{"CONFIRM-NOPE", "This confirmation link is not valid"},
		{"STOP", "You will no longer get WhatsApp messages"},
	} {
		t.Run(c.text, func(t *testing.T) {
			a := newAssistantOff(t, &fakeContactMessage{reply: c.reply, handled: true})

			err := a.uc.Execute(context.Background(), inboundEnvelope("31612345678@s.whatsapp.net", c.text, false))

			require.NoError(t, err)
			assert.Equal(t, "31612345678", a.client.sentTo)
			assert.Equal(t, c.reply, a.client.sentBody)
			require.Len(t, a.messages.created, 2, "inbound and the answer")
		})
	}
}
