package oms_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	"github.com/adirkuhn/commerceos/domain/locale"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// The language staff chose on the review screen goes with the message,
// is kept on the session for send again, and -- remembered -- becomes the
// customer's (#297 part 4).
func TestCompletePacking_theMessageInTheLanguageStaffChose(t *testing.T) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{refundScan("r-1", 1)})
	customer := "cust-1"
	f.orders.findByIDResult.CustomerID = &customer
	msgs := &stubCustomerMessages{}

	_, err := messageUseCase(t, f, msgs, "").Execute(context.Background(), appoms.CompletePackingInput{
		SessionID: "session-1", CompletedBy: "user-1",
		CustomerMessage: appoms.CustomerMessageChoice{Language: locale.Dutch, RememberLanguage: true},
	})

	require.NoError(t, err)
	assert.Equal(t, locale.Dutch, msgs.saved[0].language)
	events := itemsChangedEvents(f.outbox)
	require.Len(t, events, 1)
	data := events[0].Payload["data"].(map[string]any)
	assert.Equal(t, "nl", data["message_language"])
	assert.Equal(t, true, data["remember_language"])
	assert.Equal(t, "cust-1", data["customer_id"])
}

func TestCompletePacking_withoutAChoiceTheMessageFindsItsLanguage(t *testing.T) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{refundScan("r-1", 1)})

	// Remember without a language, or without a customer, remembers nothing.
	_, err := messageUseCase(t, f, &stubCustomerMessages{}, "").Execute(context.Background(), appoms.CompletePackingInput{
		SessionID: "session-1", CustomerMessage: appoms.CustomerMessageChoice{RememberLanguage: true},
	})

	require.NoError(t, err)
	data := itemsChangedEvents(f.outbox)[0].Payload["data"].(map[string]any)
	assert.NotContains(t, data, "message_language")
	assert.NotContains(t, data, "remember_language")
}

func TestCompletePacking_refusesAnUnknownLanguage(t *testing.T) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{refundScan("r-1", 1)})
	_, err := messageUseCase(t, f, &stubCustomerMessages{}, "").Execute(context.Background(), appoms.CompletePackingInput{
		SessionID: "session-1", CustomerMessage: appoms.CustomerMessageChoice{Language: "de"},
	})
	assert.ErrorIs(t, err, appoms.ErrCustomerMessageLanguageInvalid)
}

func TestPreviewPackingCustomerMessage_inTheChosenLanguage(t *testing.T) {
	f, p := previewFixture([]omsDomain.PackScan{refundScan("r-1", 1)})

	_, err := previewUC(t, f, p, "").Execute(context.Background(), "session-1", "", locale.Portuguese)

	require.NoError(t, err)
	assert.Equal(t, "pt-BR", p.got["data"].(map[string]any)["message_language"])
	_, err = previewUC(t, f, p, "").Execute(context.Background(), "session-1", "", "fr")
	assert.ErrorIs(t, err, appoms.ErrCustomerMessageLanguageInvalid)
}

func TestSendPackingCustomerMessageAgain_inTheLanguageItWentIn(t *testing.T) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{applied(refundScan("r-1", 1))})
	latest := &stubLatestPacking{session: &omsDomain.PackingSession{ID: "session-1", CustomerMessageLanguage: locale.English}}
	outbox := &eventrecordtest.Outbox{}
	uc := appoms.NewSendPackingCustomerMessageAgainUseCase(newMockGormDBN(t, 1), latest, f.orders, f.lineItems, f.scans, stubSKUNames{}, outbox)

	require.NoError(t, uc.Execute(context.Background(), "order-1"))

	data := outbox.Events[0].Payload["data"].(map[string]any)
	assert.Equal(t, "en", data["message_language"])
	assert.NotContains(t, data, "remember_language", "remembered the first time, if at all")
}
