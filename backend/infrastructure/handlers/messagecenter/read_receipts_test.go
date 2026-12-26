package messagecenter_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genmc "github.com/adirkuhn/commerceos/api/messagecenter"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
)

type stubReceiptSettings struct {
	out appmc.ReadReceiptSettingsView
	err error
	got *mcDomain.ReadReceiptSettings
}

func (s *stubReceiptSettings) Execute(context.Context) (appmc.ReadReceiptSettingsView, error) {
	return s.out, s.err
}

type stubUpdateReceiptSettings struct{ stubReceiptSettings }

func (s *stubUpdateReceiptSettings) Execute(_ context.Context, in mcDomain.ReadReceiptSettings) (appmc.ReadReceiptSettingsView, error) {
	s.got = &in
	if s.err != nil {
		return appmc.ReadReceiptSettingsView{}, s.err
	}
	out := s.out
	out.Settings = in
	return out, nil
}

func receiptRouter(get *stubReceiptSettings, put *stubUpdateReceiptSettings) *gin.Engine {
	return newTestRouter(sentHandler(nil, nil, nil).WithReadReceipts(get, put))
}

func TestReadReceiptSettingsHandler_get(t *testing.T) {
	get := &stubReceiptSettings{out: appmc.ReadReceiptSettingsView{Settings: mcDomain.DefaultReadReceiptSettings(),
		SenderAddress: "hello@shop.example.com", EmailInOn: false}}

	w := doRequest(receiptRouter(get, nil), http.MethodGet, "/api/v1/read-receipt-settings", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"ask":true,"address":"","sender_address":"hello@shop.example.com","email_in_on":false}`, dataOf(t, w.Body.Bytes()))

	failing := &stubReceiptSettings{err: errors.New("db down")}
	w = doRequest(receiptRouter(failing, nil), http.MethodGet, "/api/v1/read-receipt-settings", "")
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestReadReceiptSettingsHandler_put(t *testing.T) {
	put := &stubUpdateReceiptSettings{stubReceiptSettings{out: appmc.ReadReceiptSettingsView{SenderAddress: "hello@shop.example.com", EmailInOn: true}}}

	w := doRequest(receiptRouter(nil, put), http.MethodPut, "/api/v1/read-receipt-settings", `{"ask":false,"address":"receipts@shop.example.com"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, &mcDomain.ReadReceiptSettings{Ask: false, Address: "receipts@shop.example.com"}, put.got)
	var got genmc.ReadReceiptSettings
	require.NoError(t, json.Unmarshal([]byte(dataOf(t, w.Body.Bytes())), &got))
	assert.Equal(t, genmc.ReadReceiptSettings{Ask: false, Address: "receipts@shop.example.com", SenderAddress: "hello@shop.example.com", EmailInOn: true}, got)
}

func TestReadReceiptSettingsHandler_putNeedsBothFields(t *testing.T) {
	for _, body := range []string{`{"address":""}`, `{"ask":true}`, `not json`} {
		put := &stubUpdateReceiptSettings{}
		w := doRequest(receiptRouter(nil, put), http.MethodPut, "/api/v1/read-receipt-settings", body)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, body)
		assert.Nil(t, put.got, "leaving ask out never switches receipts off: %s", body)
	}
}

func TestReadReceiptSettingsHandler_aBadAddressIs422(t *testing.T) {
	put := &stubUpdateReceiptSettings{stubReceiptSettings{err: fmt.Errorf("update: %w", mcDomain.ErrReadReceiptAddress)}}
	w := doRequest(receiptRouter(nil, put), http.MethodPut, "/api/v1/read-receipt-settings", `{"ask":true,"address":"nope"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "READ_RECEIPT_ADDRESS")
}

func TestListSentEmailsHandler_showsWhoReadEachEmail(t *testing.T) {
	readAt := time.Date(2026, 12, 20, 9, 15, 0, 0, time.UTC)
	list := &stubListSent{out: &appmc.SentEmailPage{Page: 1, PerPage: 50, Total: 2, Items: []mcDomain.SentEmail{
		{ID: "m1", Source: mcDomain.SentEmailSourceInvoice, Recipient: "ana@example.com, bo@example.com", Status: mcDomain.SentEmailSent, CreatedAt: sentAt,
			Reads: []mcDomain.SentEmailRead{{Recipient: "bo@example.com", At: readAt}}},
		{ID: "m2", Source: mcDomain.SentEmailSourceAutomation, Recipient: "ana@example.com", Status: mcDomain.SentEmailSent, CreatedAt: sentAt},
	}}}

	w := doRequest(newTestRouter(sentHandler(list, nil, nil)), http.MethodGet, "/api/v1/sent-emails", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Data genmc.SentEmailList `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.Items, 2)
	assert.Equal(t, []genmc.SentEmailRead{{Recipient: "bo@example.com", ReadAt: readAt}}, body.Data.Items[0].Reads)
	assert.NotNil(t, body.Data.Items[1].Reads, "an empty list, never null")
	assert.Empty(t, body.Data.Items[1].Reads)
	assert.Contains(t, w.Body.String(), `"reads":[]`)
}

func TestGetSentEmailHandler_withItsReads(t *testing.T) {
	get := &stubGetSent{out: &mcDomain.SentEmail{ID: "m1", Source: mcDomain.SentEmailSourceQuote, Recipient: "ana@example.com", Status: mcDomain.SentEmailSent,
		CreatedAt: sentAt, Reads: []mcDomain.SentEmailRead{{Recipient: "ana@example.com", At: sentAt.Add(time.Hour)}}}}

	w := doRequest(newTestRouter(sentHandler(nil, get, nil)), http.MethodGet, "/api/v1/sent-emails/m1", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"reads":[{"read_at":"2026-10-12T10:30:00Z","recipient":"ana@example.com"}]`)
}
