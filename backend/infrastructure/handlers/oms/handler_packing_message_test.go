package oms_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	omshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/oms"
)

type stubPreviewPackingMessage struct {
	out            *appoms.PackingCustomerMessagePreview
	err            error
	gotID, gotNote string
}

func (s *stubPreviewPackingMessage) Execute(_ context.Context, id, note string) (*appoms.PackingCustomerMessagePreview, error) {
	s.gotID, s.gotNote = id, note
	return s.out, s.err
}

type stubResendPackingMessage struct {
	err   error
	gotID string
}

func (s *stubResendPackingMessage) Execute(_ context.Context, id string) error {
	s.gotID = id
	return s.err
}

func routerWithPackingMessage(preview *stubPreviewPackingMessage, resend *stubResendPackingMessage, complete *stubCompletePacking) *gin.Engine {
	h := omshandler.NewHandler(&stubListSalesOrders{}, &stubGetSalesOrder{}, &stubCreateSalesOrder{}, &stubUpdateSalesOrder{},
		&stubDeleteSalesOrder{}, &stubLinkLineItemSKU{}, &stubRetryStockDecrement{}, &stubForceAcceptStock{},
		&stubAddSalesOrderLineItem{}, &stubStartOrResumePicking{}, &stubGetPickingSession{}, &stubTouchPickingSession{}, &stubResetPickingSession{},
		&stubScanPickItem{}, &stubSubstituteLineItem{}, &stubRefundLineItem{},
		&stubResolvePickScanCode{}, &stubDeletePickScan{}, &stubPausePicking{}, &stubCompletePicking{},
		&stubBulkUpdateSalesOrderStatus{}, &stubListSalesOrderActivities{},
		&stubStartOrResumePacking{}, &stubGetPackingSession{}, &stubTouchPackingSession{}, &stubResetPackingSession{},
		&stubScanPackItem{}, &stubDeletePackScan{}, complete, &stubBuildPickList{}, &stubListPackingQueue{}, &stubMarkOrderPicked{}, &stubResolvePickScanCode{},
		omshandler.SessionLockUseCases{}, &stubListPickingQueue{}, &stubListSalesOrderLineChanges{}).
		WithOrigins(&stubOriginLister{}).WithCharges(&stubChargeLister{}).
		WithPackingMessage(omshandler.PackingMessageUCs{Preview: preview, Resend: resend})
	r := gin.New()
	genoms.RegisterHandlers(r.Group("/api/v1"), h)
	return r
}

func TestPreviewPackingCustomerMessage_showsTheMessage(t *testing.T) {
	preview := &stubPreviewPackingMessage{out: &appoms.PackingCustomerMessagePreview{
		ChangeKind: omsDomain.ItemsChangeBoth, DefaultOn: true,
		Message: &appoms.CustomerMessageRender{State: "ready", TemplateName: "Items refunded and replaced", Channel: "email",
			Recipient: "ana@example.com", Subject: "Order #1001: changes", Body: "<p>Hi</p>"},
	}}

	w := doRequest(routerWithPackingMessage(preview, &stubResendPackingMessage{}, &stubCompletePacking{}), "GET",
		"/api/v1/packing-sessions/session-1/customer-message?note=Sorry", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "session-1", preview.gotID)
	assert.Equal(t, "Sorry", preview.gotNote)
	body := w.Body.String()
	assert.Contains(t, body, `"change_kind":"both"`)
	assert.Contains(t, body, `"default_on":true`)
	assert.Contains(t, body, `"recipient":"ana@example.com"`)
	assert.Contains(t, body, `"state":"ready"`)
}

func TestPreviewPackingCustomerMessage_noChangesIsNone(t *testing.T) {
	preview := &stubPreviewPackingMessage{out: &appoms.PackingCustomerMessagePreview{DefaultOn: true}}

	w := doRequest(routerWithPackingMessage(preview, &stubResendPackingMessage{}, &stubCompletePacking{}), "GET",
		"/api/v1/packing-sessions/session-1/customer-message", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"change_kind":"none"`)
	assert.NotContains(t, w.Body.String(), `"message":{`)
}

func TestPreviewPackingCustomerMessage_errors(t *testing.T) {
	for err, want := range map[error]int{
		omsDomain.ErrPackingSessionNotFound: http.StatusNotFound,
		appoms.ErrCustomerNoteTooLong:       http.StatusUnprocessableEntity,
	} {
		w := doRequest(routerWithPackingMessage(&stubPreviewPackingMessage{err: err}, &stubResendPackingMessage{}, &stubCompletePacking{}), "GET",
			"/api/v1/packing-sessions/session-1/customer-message", nil)
		assert.Equal(t, want, w.Code, err.Error())
	}
	w := doRequest(routerWithPackingMessage(&stubPreviewPackingMessage{err: appoms.ErrCustomerNoteTooLong}, &stubResendPackingMessage{}, &stubCompletePacking{}), "GET",
		"/api/v1/packing-sessions/session-1/customer-message", nil)
	assert.Contains(t, w.Body.String(), "PACKING_CUSTOMER_NOTE_TOO_LONG")
}

func TestResendPackingMessage_queuesIt(t *testing.T) {
	resend := &stubResendPackingMessage{}

	w := doRequest(routerWithPackingMessage(&stubPreviewPackingMessage{}, resend, &stubCompletePacking{}), "POST",
		"/api/v1/sales-orders/order-1/resend-packing-message", nil)

	require.Equal(t, http.StatusAccepted, w.Code)
	assert.Equal(t, "order-1", resend.gotID)
	assert.Contains(t, w.Body.String(), `"queued":true`)
}

func TestResendPackingMessage_errors(t *testing.T) {
	for err, want := range map[error]int{
		omsDomain.ErrSalesOrderNotFound:    http.StatusNotFound,
		appoms.ErrNoPackingCustomerMessage: http.StatusUnprocessableEntity,
	} {
		w := doRequest(routerWithPackingMessage(&stubPreviewPackingMessage{}, &stubResendPackingMessage{err: err}, &stubCompletePacking{}), "POST",
			"/api/v1/sales-orders/order-1/resend-packing-message", nil)
		assert.Equal(t, want, w.Code, err.Error())
	}
}

func TestCompletePacking_passesTheCustomerMessageChoice(t *testing.T) {
	complete := &stubCompletePacking{out: &appoms.CompletePackingResult{Completed: true, CustomerMessage: true}}

	w := doRequest(routerWithPackingMessage(&stubPreviewPackingMessage{}, &stubResendPackingMessage{}, complete), "POST",
		"/api/v1/packing-sessions/session-1/complete", map[string]any{"customer_message": map[string]any{"send": false, "note": "Sorry"}})

	require.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, complete.gotIn.CustomerMessage.Send)
	assert.False(t, *complete.gotIn.CustomerMessage.Send)
	assert.Equal(t, "Sorry", complete.gotIn.CustomerMessage.Note)
	assert.Contains(t, w.Body.String(), `"customer_message":true`)
}

func TestCompletePacking_withoutAChoiceTakesTheDefault(t *testing.T) {
	complete := &stubCompletePacking{}

	w := doRequest(routerWithPackingMessage(&stubPreviewPackingMessage{}, &stubResendPackingMessage{}, complete), "POST",
		"/api/v1/packing-sessions/session-1/complete", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Nil(t, complete.gotIn.CustomerMessage.Send)
}
