package whatsapp_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appwhatsapp "github.com/adirkuhn/commerceos/application/whatsapp"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

// keptMessages is the sent-message history: saved before sending (err:
// not saved, not sent), a key that did not fail sent once.
type keptMessages struct {
	kept []mcDomain.SentEmail
	err  error
}

func (h *keptMessages) Keep(ctx context.Context, e mcDomain.SentEmail, send func(context.Context) error) error {
	if h.err != nil {
		return fmt.Errorf("not saved: %w", h.err)
	}
	for _, k := range h.kept {
		if e.DedupeKey != "" && k.DedupeKey == e.DedupeKey && k.Status != mcDomain.SentEmailFailed {
			return mcDomain.ErrSentEmailDuplicate
		}
	}
	err := send(ctx)
	e.Status = mcDomain.SentEmailSent
	if err != nil {
		e.Status = mcDomain.SentEmailFailed
	}
	h.kept = append(h.kept, e)
	return err
}

func TestBotReply_isSavedBeforeItGoes(t *testing.T) {
	client, history := &fakeEvolutionAPIClient{}, &keptMessages{}
	uc := appwhatsapp.NewHandleInboundMessageUseCase(
		newMockGormDB(t, 2),
		&fakeConnectionRepo{conns: []integrationsDomain.Connection{whatsappConnection(t)}},
		&fakeEvolutionAPIClientFactory{client: client},
		testEncryptionSecret,
		&fakeProductInfoLookup{info: &appwhatsapp.ProductInfo{ProductName: "Widget", SKUCode: "ABC123", StockQuantity: 7, CurrencyCode: "EUR"}},
		&fakeCustomerRepo{byPhone: map[string]customersDomain.Customer{"31612345678": {ID: "cust-1", FirstName: "Jane"}}},
		nil,
		&fakeMessageRepo{}, nil, nil, &eventrecordtest.Outbox{}).WithHistory(history)

	require.NoError(t, uc.Execute(context.Background(), inboundEnvelope("31612345678@s.whatsapp.net", "STOCK ABC123", false)))

	require.Len(t, history.kept, 1)
	k := history.kept[0]
	assert.Equal(t, mcDomain.SentEmailSourceWhatsAppBot, k.Source)
	assert.Equal(t, messaging.ChannelWhatsApp, k.Channel)
	assert.Equal(t, "31612345678", k.Recipient)
	assert.Equal(t, mcDomain.TextBody(client.sentBody), k.HTMLBody)
	assert.Equal(t, "cust-1", k.CustomerID)
	assert.Equal(t, "whatsapp_bot:evt-1", k.DedupeKey)
}

func TestBotReply_notSavedIsNotSent(t *testing.T) {
	client := &fakeEvolutionAPIClient{}
	uc := appwhatsapp.NewHandleInboundMessageUseCase(
		newMockGormDB(t, 1),
		&fakeConnectionRepo{conns: []integrationsDomain.Connection{whatsappConnection(t)}},
		&fakeEvolutionAPIClientFactory{client: client},
		testEncryptionSecret,
		&fakeProductInfoLookup{info: &appwhatsapp.ProductInfo{ProductName: "Widget", SKUCode: "ABC123"}},
		&fakeCustomerRepo{},
		nil,
		&fakeMessageRepo{}, nil, nil, &eventrecordtest.Outbox{}).WithHistory(&keptMessages{err: errors.New("db down")})

	assert.Error(t, uc.Execute(context.Background(), inboundEnvelope("31612345678@s.whatsapp.net", "STOCK ABC123", false)))
	assert.Empty(t, client.sentTo)
}
