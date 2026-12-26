package oms_test

import (
	"context"
	"errors"
	"github.com/adirkuhn/commerceos/domain/locale"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	"github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

type stubCustomerMessages struct {
	saved []savedCustomerMessage
	err   error
}

type savedCustomerMessage struct {
	session  string
	notify   bool
	note     string
	language locale.Locale
}

func (s *stubCustomerMessages) SaveCustomerMessage(_ context.Context, sessionID string, notify bool, note string, language locale.Locale) error {
	s.saved = append(s.saved, savedCustomerMessage{sessionID, notify, note, language})
	return s.err
}

type stubSKUNames map[string]string

func (s stubSKUNames) NameOf(_ context.Context, id string) (string, error) { return s[id], nil }

func boolPtr(b bool) *bool { return &b }

func refundScan(id string, qty int64) omsDomain.PackScan {
	return omsDomain.PackScan{ID: id, LineItemID: strPtrLI("li-1"), SKUID: "sku-1", ActionType: omsDomain.PackScanActionRefund, Quantity: qty, Reason: "no stock"}
}

func substituteScan(id string) omsDomain.PackScan {
	covered := int64(1)
	return omsDomain.PackScan{ID: id, LineItemID: strPtrLI("li-1"), SKUID: "sku-sub", ActionType: omsDomain.PackScanActionSubstitute, Quantity: 1, OriginalQtyCovered: &covered}
}

func messageUseCase(t *testing.T, f completePackingFixture, msgs *stubCustomerMessages, origin integrations.Origin) *appoms.CompletePackingUseCase {
	return f.useCase(t).WithCustomerMessage(appoms.CustomerMessageDeps{
		Sessions: msgs, Origins: &stubOrigins{source: origin}, Names: stubSKUNames{"sku-sub": "Widget XL"},
	})
}

func itemsChangedEvents(o *eventrecordtest.Outbox) []eventrecordtest.Event {
	var out []eventrecordtest.Event
	for _, e := range o.Events {
		if e.Subject == "oms.sales_order.items_changed" {
			out = append(out, e)
		}
	}
	return out
}

func TestCompletePacking_refundAndReplacementRaiseOneBothMessage(t *testing.T) {
	line := widget()
	line.TotalMinorUnits, line.TotalIncludesTax = 1000, true
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{line}, []omsDomain.PackScan{refundScan("r-1", 1), substituteScan("s-1")})
	msgs := &stubCustomerMessages{}

	result, err := messageUseCase(t, f, msgs, "").Execute(context.Background(), appoms.CompletePackingInput{
		SessionID: "session-1", CompletedBy: "user-1", CustomerMessage: appoms.CustomerMessageChoice{Note: "  Sorry!  "},
	})

	require.NoError(t, err)
	assert.True(t, result.CustomerMessage)
	assert.Equal(t, []savedCustomerMessage{{"session-1", true, "Sorry!", ""}}, msgs.saved, "on by default, kept on the session")
	events := itemsChangedEvents(f.outbox)
	require.Len(t, events, 1, "one message for every change of the order")
	data := events[0].Payload["data"].(map[string]any)
	assert.Equal(t, "order-1", events[0].Payload["entity_id"])
	assert.Equal(t, "both", data["change_kind"])
	assert.Equal(t, "session-1", data["message_key"], "one message per packing session")
	assert.Equal(t, "Sorry!", data["staff_note"])
	assert.Equal(t, float64(500), data["refund_total_minor_units"])
	replaced := data["replaced_items"].([]any)
	require.Len(t, replaced, 1)
	assert.Equal(t, "Widget XL", replaced[0].(map[string]any)["new_name"])
	assert.Equal(t, "Widget", replaced[0].(map[string]any)["original_name"])
}

func TestCompletePacking_onlyRefundIsRefundOnlyReplacementIsReplacement(t *testing.T) {
	for kind, scan := range map[string]omsDomain.PackScan{"refund": refundScan("r-1", 1), "replacement": substituteScan("s-1")} {
		f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{scan})

		_, err := messageUseCase(t, f, &stubCustomerMessages{}, "").Execute(context.Background(), appoms.CompletePackingInput{SessionID: "session-1"})

		require.NoError(t, err)
		events := itemsChangedEvents(f.outbox)
		require.Len(t, events, 1, kind)
		assert.Equal(t, kind, events[0].Payload["data"].(map[string]any)["change_kind"])
	}
}

func TestCompletePacking_aReplacementShippedWithoutIsNoReplacement(t *testing.T) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{refundScan("r-1", 1), substituteScan("s-1")})

	_, err := messageUseCase(t, f, &stubCustomerMessages{}, "").Execute(context.Background(), appoms.CompletePackingInput{
		SessionID: "session-1", Resolutions: map[string]appoms.StockShortfallResolution{"s-1": appoms.StockShortfallWithoutItem},
	})

	require.NoError(t, err)
	events := itemsChangedEvents(f.outbox)
	require.Len(t, events, 1)
	data := events[0].Payload["data"].(map[string]any)
	assert.Equal(t, "refund", data["change_kind"], "decided at the last moment: it is shipped without, not replaced")
	assert.Empty(t, data["replaced_items"])
}

func TestCompletePacking_extraItemsAloneTellNobody(t *testing.T) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{
		{ID: "x-1", SKUID: "sku-extra", ActionType: omsDomain.PackScanActionFreebie, Quantity: 1, Reason: "Sample"},
	})

	result, err := messageUseCase(t, f, &stubCustomerMessages{}, "").Execute(context.Background(), appoms.CompletePackingInput{SessionID: "session-1"})

	require.NoError(t, err)
	assert.False(t, result.CustomerMessage)
	assert.Empty(t, itemsChangedEvents(f.outbox))
}

func TestCompletePacking_switchedOffRaisesNoMessage(t *testing.T) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{refundScan("r-1", 1)})
	msgs := &stubCustomerMessages{}

	result, err := messageUseCase(t, f, msgs, "").Execute(context.Background(), appoms.CompletePackingInput{
		SessionID: "session-1", CustomerMessage: appoms.CustomerMessageChoice{Send: boolPtr(false)},
	})

	require.NoError(t, err)
	assert.True(t, result.Completed)
	assert.False(t, result.CustomerMessage)
	assert.Empty(t, itemsChangedEvents(f.outbox))
	assert.Equal(t, []savedCustomerMessage{{"session-1", false, "", ""}}, msgs.saved)
}

func TestCompletePacking_bolOrdersAreOffByDefaultButStaffMaySwitchItOn(t *testing.T) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{refundScan("r-1", 1)})
	_, err := messageUseCase(t, f, &stubCustomerMessages{}, integrations.OriginBol).Execute(context.Background(), appoms.CompletePackingInput{SessionID: "session-1"})
	require.NoError(t, err)
	assert.Empty(t, itemsChangedEvents(f.outbox), "Bol has its own rules for contacting its customers")

	f = newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{refundScan("r-1", 1)})
	_, err = messageUseCase(t, f, &stubCustomerMessages{}, integrations.OriginBol).Execute(context.Background(), appoms.CompletePackingInput{
		SessionID: "session-1", CustomerMessage: appoms.CustomerMessageChoice{Send: boolPtr(true)},
	})
	require.NoError(t, err)
	assert.Len(t, itemsChangedEvents(f.outbox), 1)
}

func TestCompletePacking_wooCommerceOrdersAreOnByDefault(t *testing.T) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{refundScan("r-1", 1)})
	_, err := messageUseCase(t, f, &stubCustomerMessages{}, integrations.OriginWooCommerce).Execute(context.Background(), appoms.CompletePackingInput{SessionID: "session-1"})
	require.NoError(t, err)
	assert.Len(t, itemsChangedEvents(f.outbox), 1)
}

func TestCompletePacking_aNoteTooLongIsRefusedBeforeAnything(t *testing.T) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, nil)
	long := make([]rune, omsDomain.MaxCustomerNote+1)
	for i := range long {
		long[i] = 'a'
	}

	_, err := messageUseCase(t, f, &stubCustomerMessages{}, "").Execute(context.Background(), appoms.CompletePackingInput{
		SessionID: "session-1", CustomerMessage: appoms.CustomerMessageChoice{Note: string(long)},
	})

	assert.ErrorIs(t, err, appoms.ErrCustomerNoteTooLong)
	assert.Empty(t, f.sessions.updated)
}

func TestCompletePacking_aSecondFinishRaisesNoSecondMessage(t *testing.T) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{refundScan("r-1", 1)})
	uc := messageUseCase(t, f, &stubCustomerMessages{}, "")
	_, err := uc.Execute(context.Background(), appoms.CompletePackingInput{SessionID: "session-1"})
	require.NoError(t, err)
	f.sessions.findByIDResult.Status = omsDomain.PackingSessionStatusCompleted

	_, err = uc.Execute(context.Background(), appoms.CompletePackingInput{SessionID: "session-1"})

	assert.ErrorIs(t, err, omsDomain.ErrPackingSessionNotActive)
	assert.Len(t, itemsChangedEvents(f.outbox), 1)
}

func TestCompletePacking_savingTheChoiceFailsTheFinish(t *testing.T) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{refundScan("r-1", 1)})
	boom := errors.New("db down")

	_, err := messageUseCase(t, f, &stubCustomerMessages{err: boom}, "").Execute(context.Background(), appoms.CompletePackingInput{SessionID: "session-1"})

	assert.ErrorIs(t, err, boom)
	assert.Empty(t, f.sessions.updated, "nothing applied")
}
