package whatsapp_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appwhatsapp "github.com/adirkuhn/commerceos/application/whatsapp"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

type fakeContactMessage struct {
	reply       string
	handled     bool
	phone, text string
}

func (f *fakeContactMessage) Execute(_ context.Context, phone, text string) (string, bool, error) {
	f.phone, f.text = phone, text
	return f.reply, f.handled, nil
}

func inboundWithContact(t *testing.T, client *fakeEvolutionAPIClient, handlers ...appwhatsapp.ContactMessageHandler) *appwhatsapp.HandleInboundMessageUseCase {
	return appwhatsapp.NewHandleInboundMessageUseCase(
		newMockGormDB(t, 2),
		&fakeConnectionRepo{conns: []integrationsDomain.Connection{whatsappConnection(t)}},
		&fakeEvolutionAPIClientFactory{client: client},
		testEncryptionSecret,
		&fakeProductInfoLookup{info: &appwhatsapp.ProductInfo{ProductName: "Widget", SKUCode: "ABC123"}},
		&fakeCustomerRepo{}, nil, &fakeMessageRepo{}, nil, nil, &eventrecordtest.Outbox{}).WithContactMessages(handlers...)
}

// #344: a confirmation link's message (or STOP) is answered by its own
// handler, before the shop's bot.
func TestHandleInboundMessage_contactMessagesComeFirst(t *testing.T) {
	client := &fakeEvolutionAPIClient{}
	skip := &fakeContactMessage{}
	confirm := &fakeContactMessage{reply: "Thank you! This number is confirmed", handled: true}
	err := inboundWithContact(t, client, skip, confirm).Execute(context.Background(), inboundEnvelope("31612345678@s.whatsapp.net", "CONFIRM-ABCDEFGH", false))
	require.NoError(t, err)
	assert.Equal(t, "31612345678", confirm.phone)
	assert.Equal(t, "CONFIRM-ABCDEFGH", confirm.text)
	assert.Equal(t, "Thank you! This number is confirmed", client.sentBody, "no greeting, no bot help")
}

func TestHandleInboundMessage_otherMessagesGoToTheBot(t *testing.T) {
	client := &fakeEvolutionAPIClient{}
	err := inboundWithContact(t, client, &fakeContactMessage{}).Execute(context.Background(), inboundEnvelope("31612345678@s.whatsapp.net", "STOCK ABC123", false))
	require.NoError(t, err)
	assert.Contains(t, client.sentBody, "Widget")
}
