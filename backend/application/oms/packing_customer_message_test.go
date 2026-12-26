package oms_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	"github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

type stubPreviewer struct {
	got     map[string]any
	subject string
	out     *appoms.CustomerMessageRender
}

func (s *stubPreviewer) Preview(_ context.Context, subject string, payload map[string]any) (*appoms.CustomerMessageRender, error) {
	s.subject, s.got = subject, payload
	return s.out, nil
}

func previewFixture(scans []omsDomain.PackScan) (completePackingFixture, *stubPreviewer) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, scans)
	return f, &stubPreviewer{out: &appoms.CustomerMessageRender{State: "ready", Recipient: "ana@example.com", Channel: "email", Subject: "Order #1"}}
}

func previewUC(t *testing.T, f completePackingFixture, p *stubPreviewer, origin integrations.Origin) *appoms.PreviewPackingCustomerMessageUseCase {
	return appoms.NewPreviewPackingCustomerMessageUseCase(newMockGormDBN(t, 1), f.sessions, f.orders, f.lineItems, f.scans,
		appoms.CustomerMessageDeps{Origins: &stubOrigins{source: origin}, Names: stubSKUNames{"sku-sub": "Widget XL"}}, p)
}

func TestPreviewPackingCustomerMessage_rendersTheMessageWithTheNote(t *testing.T) {
	f, p := previewFixture([]omsDomain.PackScan{refundScan("r-1", 1), substituteScan("s-1")})

	got, err := previewUC(t, f, p, "").Execute(context.Background(), "session-1", "Sorry", "")

	require.NoError(t, err)
	assert.Equal(t, omsDomain.ItemsChangeBoth, got.ChangeKind)
	assert.True(t, got.DefaultOn)
	assert.Equal(t, "ana@example.com", got.Message.Recipient)
	assert.Equal(t, "oms.sales_order.items_changed", p.subject)
	data := p.got["data"].(map[string]any)
	assert.Equal(t, "Sorry", data["staff_note"])
	assert.Equal(t, "both", data["change_kind"])
}

func TestPreviewPackingCustomerMessage_noRefundsOrReplacementsNoMessage(t *testing.T) {
	f, p := previewFixture([]omsDomain.PackScan{{ID: "x-1", SKUID: "sku-x", ActionType: omsDomain.PackScanActionFreebie, Quantity: 1, Reason: "Gift"}})

	got, err := previewUC(t, f, p, "").Execute(context.Background(), "session-1", "", "")

	require.NoError(t, err)
	assert.Equal(t, omsDomain.ItemsChangeNone, got.ChangeKind)
	assert.Nil(t, got.Message)
	assert.Nil(t, p.got, "nothing to preview")
}

func TestPreviewPackingCustomerMessage_bolIsOffByDefault(t *testing.T) {
	f, p := previewFixture([]omsDomain.PackScan{refundScan("r-1", 1)})

	got, err := previewUC(t, f, p, integrations.OriginBol).Execute(context.Background(), "session-1", "", "")

	require.NoError(t, err)
	assert.False(t, got.DefaultOn)
	assert.NotNil(t, got.Message, "still previewed, staff may switch it on")
}

type stubLatestPacking struct {
	session *omsDomain.PackingSession
	err     error
	told    bool
	gotLine string
}

func (s *stubLatestPacking) LatestCompletedBySalesOrder(context.Context, string) (*omsDomain.PackingSession, error) {
	return s.session, s.err
}

func (s *stubLatestPacking) RefundToldToCustomer(_ context.Context, _, lineItemID string) (bool, error) {
	s.gotLine = lineItemID
	return s.told, s.err
}

func applied(s omsDomain.PackScan) omsDomain.PackScan {
	at := time.Now()
	s.ReplayedAt = &at
	return s
}

func TestSendPackingCustomerMessageAgain_raisesTheMessageUnderANewKey(t *testing.T) {
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, []omsDomain.PackScan{applied(refundScan("r-1", 1))})
	latest := &stubLatestPacking{session: &omsDomain.PackingSession{ID: "session-1", CustomerNote: "Sorry"}}
	outbox := &eventrecordtest.Outbox{}
	uc := appoms.NewSendPackingCustomerMessageAgainUseCase(newMockGormDBN(t, 2), latest, f.orders, f.lineItems, f.scans, stubSKUNames{}, outbox)

	require.NoError(t, uc.Execute(context.Background(), "order-1"))
	require.NoError(t, uc.Execute(context.Background(), "order-1"))

	require.Len(t, outbox.Events, 2)
	first, second := outbox.Events[0].Payload["data"].(map[string]any), outbox.Events[1].Payload["data"].(map[string]any)
	assert.Equal(t, "refund", first["change_kind"])
	assert.Equal(t, true, first["resend"])
	assert.Equal(t, "Sorry", first["staff_note"], "with the note it had")
	assert.Contains(t, first["message_key"], "session-1:again:")
	assert.NotEqual(t, first["message_key"], second["message_key"], "each send again is its own message")
}

func TestSendPackingCustomerMessageAgain_nothingToTell(t *testing.T) {
	for name, latest := range map[string]*stubLatestPacking{
		"never packed":            {},
		"packing changed nothing": {session: &omsDomain.PackingSession{ID: "session-1"}},
	} {
		f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{widget()}, nil)
		uc := appoms.NewSendPackingCustomerMessageAgainUseCase(newMockGormDBN(t, 1), latest, f.orders, f.lineItems, f.scans, stubSKUNames{}, &eventrecordtest.Outbox{})

		assert.ErrorIs(t, uc.Execute(context.Background(), "order-1"), appoms.ErrNoPackingCustomerMessage, name)
	}
}

func TestRefundsToldInPacking_asksAboutTheRefundedLine(t *testing.T) {
	latest := &stubLatestPacking{told: true}
	told, err := appoms.RefundsToldInPacking{Packing: latest}.Suppressed(context.Background(), map[string]any{"sales_order_id": "order-1", "line_item_id": "li-1"})
	require.NoError(t, err)
	assert.True(t, told)
	assert.Equal(t, "li-1", latest.gotLine)

	told, err = appoms.RefundsToldInPacking{Packing: latest}.Suppressed(context.Background(), map[string]any{"sales_order_id": "order-1"})
	require.NoError(t, err)
	assert.False(t, told, "a refund without a line is never covered")

	_, err = appoms.RefundsToldInPacking{Packing: &stubLatestPacking{err: errors.New("boom")}}.Suppressed(context.Background(),
		map[string]any{"sales_order_id": "order-1", "line_item_id": "li-1"})
	assert.Error(t, err)
}
