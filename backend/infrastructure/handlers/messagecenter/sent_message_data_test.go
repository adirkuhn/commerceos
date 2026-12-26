package messagecenter_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genmc "github.com/adirkuhn/commerceos/api/messagecenter"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	mchandler "github.com/adirkuhn/commerceos/infrastructure/handlers/messagecenter"
)

const (
	someOrder    = "7b0c7f52-3d0e-4a59-9a43-2f3c1e0d9a11"
	someCustomer = "2f9a4c1e-8b7d-4e3a-a1c2-5d6e7f8a9b0c"
)

type stubExportSent struct {
	out []mcDomain.SentEmail
	err error
	got string
}

func (s *stubExportSent) Execute(_ context.Context, customerID string) ([]mcDomain.SentEmail, error) {
	s.got = customerID
	return s.out, s.err
}

type stubEraseSent struct {
	n   int
	err error
	got string
}

func (s *stubEraseSent) Execute(_ context.Context, customerID string) (int, error) {
	s.got = customerID
	return s.n, s.err
}

type stubSentSettings struct {
	out mcDomain.SentEmailSettings
	err error
	got *mcDomain.SentEmailSettings
}

func (s *stubSentSettings) Execute(context.Context) (mcDomain.SentEmailSettings, error) {
	return s.out, s.err
}

type stubUpdateSentSettings struct{ stubSentSettings }

func (s *stubUpdateSentSettings) Execute(_ context.Context, in mcDomain.SentEmailSettings) (mcDomain.SentEmailSettings, error) {
	s.got = &in
	if s.err != nil {
		return mcDomain.SentEmailSettings{}, s.err
	}
	return in, nil
}

func dataHandler(list *stubListSent, export *stubExportSent, erase *stubEraseSent, get *stubSentSettings, put *stubUpdateSentSettings) *mchandler.Handler {
	return sentHandler(list, nil, nil).WithSentEmailData(export, erase, get, put)
}

func TestListSentEmailsHandler_byOrderCustomerAndChannel(t *testing.T) {
	list := &stubListSent{out: &appmc.SentEmailPage{Page: 1, PerPage: 50, Total: 1, Items: []mcDomain.SentEmail{{
		ID: "m1", Source: mcDomain.SentEmailSourceOrderUpdate, Channel: messaging.ChannelWhatsApp, Recipient: "31612345678",
		Status: mcDomain.SentEmailSent, SalesOrderID: someOrder, OrderNumber: "1001", CustomerID: someCustomer, CustomerName: "Jane Voorbeeld",
		CreatedAt: sentAt,
	}}}}

	w := doRequest(newTestRouter(dataHandler(list, nil, nil, nil, nil)), http.MethodGet,
		"/api/v1/sent-emails?channel=whatsapp&sales_order_id="+someOrder+"&customer_id="+someCustomer, "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, messaging.ChannelWhatsApp, list.got.Channel)
	assert.Equal(t, someOrder, list.got.SalesOrderID)
	assert.Equal(t, someCustomer, list.got.CustomerID)
	var body struct {
		Data genmc.SentEmailList `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.Items, 1)
	got := body.Data.Items[0]
	assert.Equal(t, genmc.SentMessageChannelWhatsapp, got.Channel)
	assert.Equal(t, genmc.OrderUpdate, got.Source)
	assert.Equal(t, "1001", got.OrderNumber)
	assert.Equal(t, "Jane Voorbeeld", got.CustomerName)
}

func TestListSentEmailsHandler_badFiltersAre400Or422(t *testing.T) {
	r := newTestRouter(dataHandler(&stubListSent{out: &appmc.SentEmailPage{}}, nil, nil, nil, nil))
	assert.Equal(t, http.StatusBadRequest, doRequest(r, http.MethodGet, "/api/v1/sent-emails?sales_order_id=nope", "").Code)
	assert.Equal(t, http.StatusBadRequest, doRequest(r, http.MethodGet, "/api/v1/sent-emails?customer_id=nope", "").Code)

	bad := &stubListSent{err: fmt.Errorf("listSentEmails: %w", mcDomain.ErrSentEmailFilter)}
	w := doRequest(newTestRouter(dataHandler(bad, nil, nil, nil, nil)), http.MethodGet, "/api/v1/sent-emails?channel=sms", "")
	assert.Contains(t, []int{http.StatusBadRequest, http.StatusUnprocessableEntity}, w.Code)
}

func TestExportSentEmailsHandler(t *testing.T) {
	export := &stubExportSent{out: []mcDomain.SentEmail{{ID: "m1", Source: mcDomain.SentEmailSourceAutomation, Recipient: "jane@example.com",
		Subject: "Order", HTMLBody: "<p>Hi</p>", Status: mcDomain.SentEmailSent, CustomerID: someCustomer, CreatedAt: sentAt}}}

	w := doRequest(newTestRouter(dataHandler(nil, export, nil, nil, nil)), http.MethodGet, "/api/v1/sent-emails/export?customer_id="+someCustomer, "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, someCustomer, export.got)
	var body struct {
		Data []genmc.SentEmail `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data, 1)
	assert.Equal(t, "<p>Hi</p>", body.Data[0].HtmlBody, "the exact words")

	w = doRequest(newTestRouter(dataHandler(nil, export, nil, nil, nil)), http.MethodGet, "/api/v1/sent-emails/export", "")
	assert.Equal(t, http.StatusBadRequest, w.Code, "the customer is required")
}

func TestEraseSentEmailsHandler(t *testing.T) {
	erase := &stubEraseSent{n: 4}

	w := doRequest(newTestRouter(dataHandler(nil, nil, erase, nil, nil)), http.MethodPost, "/api/v1/sent-emails/erase", `{"customer_id":"`+someCustomer+`"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, someCustomer, erase.got)
	assert.JSONEq(t, `{"deleted":4}`, dataOf(t, w.Body.Bytes()))

	none := &stubEraseSent{err: mcDomain.ErrSentEmailCustomer}
	w = doRequest(newTestRouter(dataHandler(nil, nil, none, nil, nil)), http.MethodPost, "/api/v1/sent-emails/erase", `{}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Empty(t, none.got, "no customer named")

	missing := &stubEraseSent{err: fmt.Errorf("erase: %w", mcDomain.ErrSentEmailCustomer)}
	w = doRequest(newTestRouter(dataHandler(nil, nil, missing, nil, nil)), http.MethodPost, "/api/v1/sent-emails/erase",
		`{"customer_id":"`+someCustomer+`"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "SENT_EMAIL_CUSTOMER_REQUIRED")
}

func TestSentEmailSettingsHandler(t *testing.T) {
	days := 365
	get := &stubSentSettings{out: mcDomain.SentEmailSettings{KeepDays: &days}}
	w := doRequest(newTestRouter(dataHandler(nil, nil, nil, get, nil)), http.MethodGet, "/api/v1/sent-email-settings", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"keep_days":365}`, dataOf(t, w.Body.Bytes()))

	forever := &stubSentSettings{}
	w = doRequest(newTestRouter(dataHandler(nil, nil, nil, forever, nil)), http.MethodGet, "/api/v1/sent-email-settings", "")
	assert.JSONEq(t, `{"keep_days":null}`, dataOf(t, w.Body.Bytes()), "kept forever")

	put := &stubUpdateSentSettings{}
	w = doRequest(newTestRouter(dataHandler(nil, nil, nil, nil, put)), http.MethodPut, "/api/v1/sent-email-settings", `{"keep_days":30}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, put.got.KeepDays)
	assert.Equal(t, 30, *put.got.KeepDays)

	refused := &stubUpdateSentSettings{stubSentSettings{err: fmt.Errorf("update: %w", mcDomain.ErrSentEmailKeepDays)}}
	w = doRequest(newTestRouter(dataHandler(nil, nil, nil, nil, refused)), http.MethodPut, "/api/v1/sent-email-settings", `{"keep_days":0}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "SENT_EMAIL_KEEP_DAYS")
}

func dataOf(t *testing.T, raw []byte) string {
	t.Helper()
	var body struct {
		Data json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(raw, &body))
	return string(body.Data)
}
