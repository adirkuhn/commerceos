package integrations_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	integrationshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/integrations"
)

type stubRegisterPaymentWebhook struct {
	err  error
	conn string
}

func (s *stubRegisterPaymentWebhook) Execute(_ context.Context, id string) error {
	s.conn = id
	return s.err
}

func paymentWebhookRouter(uc *stubRegisterPaymentWebhook) *gin.Engine {
	h := newPaymentTestHandler(&stubConnectStripe{}, &stubConnectRevolut{}, &stubListPaymentConnections{}).WithPaymentWebhooks(uc)
	r := gin.New()
	integrationshandler.RegisterRoutes(r.Group("/api/v1"), h)
	return r
}

func TestRegisterPaymentWebhookHandler(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{nil, http.StatusOK, ""},
		{fmt.Errorf("x: %w", integrationsDomain.ErrPaymentWebhookPermission), http.StatusUnprocessableEntity, "PAYMENT_WEBHOOK_PERMISSION"},
		{integrationsDomain.ErrPaymentWebhookKeyRejected, http.StatusUnprocessableEntity, "PAYMENT_WEBHOOK_KEY_REJECTED"},
		{integrationsDomain.ErrPaymentWebhookUnsupported, http.StatusUnprocessableEntity, "PAYMENT_WEBHOOK_UNSUPPORTED"},
		{integrationsDomain.ErrPaymentWebhookFailed, http.StatusBadGateway, "PAYMENT_WEBHOOK_FAILED"},
		{integrationsDomain.ErrConnectionNotFound, http.StatusNotFound, ""},
	}
	for _, tc := range cases {
		uc := &stubRegisterPaymentWebhook{err: tc.err}
		w := doRequest(paymentWebhookRouter(uc), http.MethodPost, "/api/v1/integrations/connections/conn-1/payment-webhook", nil)

		require.Equal(t, tc.status, w.Code, "%v: %s", tc.err, w.Body.String())
		assert.Equal(t, "conn-1", uc.conn)
		var body struct {
			Data  *struct{ Registered bool } `json:"data"`
			Error *struct{ Code string }     `json:"error"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		if tc.err == nil {
			require.NotNil(t, body.Data)
			assert.True(t, body.Data.Registered)
		} else if tc.code != "" {
			require.NotNil(t, body.Error)
			assert.Equal(t, tc.code, body.Error.Code)
		}
	}
}

func TestConnectStripeHandler_saysWhetherTheWebhookWasRegistered(t *testing.T) {
	conn := &integrationsDomain.Connection{ID: "conn-stripe-1", Provider: integrationsDomain.ProviderStripe, Status: integrationsDomain.StatusConnected}
	for _, res := range []*appintegrations.ConnectStripeResult{
		{Connection: conn, WebhookURL: "u", WebhookRegistered: true},
		{Connection: conn, WebhookURL: "u", WebhookErrorCode: "PAYMENT_WEBHOOK_PERMISSION"},
	} {
		h := newPaymentTestHandler(&stubConnectStripe{out: res}, &stubConnectRevolut{}, &stubListPaymentConnections{})
		r := gin.New()
		integrationshandler.RegisterRoutes(r.Group("/api/v1"), h)
		w := doRequest(r, http.MethodPost, "/api/v1/integrations/stripe/connect", map[string]string{"secret_key": "sk_test_secret"})
		require.Equal(t, http.StatusOK, w.Code)
		var body struct {
			Data struct {
				WebhookRegistered bool    `json:"webhook_registered"`
				WebhookErrorCode  *string `json:"webhook_error_code"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		assert.Equal(t, res.WebhookRegistered, body.Data.WebhookRegistered)
		if res.WebhookErrorCode == "" {
			assert.Nil(t, body.Data.WebhookErrorCode)
		} else {
			require.NotNil(t, body.Data.WebhookErrorCode)
			assert.Equal(t, res.WebhookErrorCode, *body.Data.WebhookErrorCode)
		}
	}
}
