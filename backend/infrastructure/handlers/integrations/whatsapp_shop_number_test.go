package integrations_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	integrationshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/integrations"
)

type stubSetShopNumber struct {
	id, phone string
	err       error
}

func (s *stubSetShopNumber) Execute(_ context.Context, id, phone string) (*integrationsDomain.Connection, error) {
	s.id, s.phone = id, phone
	if s.err != nil {
		return nil, s.err
	}
	n := "31201234567"
	return &integrationsDomain.Connection{ID: id, Provider: integrationsDomain.ProviderWhatsApp, WhatsAppShopPhoneE164: &n}, nil
}

func shopNumberRouter(s *stubSetShopNumber) *gin.Engine {
	h := newWebhookAdminTestHandler(&stubSetWebhookSecret{}, &stubListWebhookFallbackEvents{}, &stubRetryWebhookFallbackEvent{}, &stubAbandonWebhookFallbackEvent{},
		&stubAbandonAllWebhookFallbackEvents{}, &stubSetWhatsAppTestMode{}, &stubSetWhatsAppAIParsing{}, &stubUpdateWhatsAppCredentials{}).WithWhatsAppShopNumber(s)
	r := gin.New()
	integrationshandler.RegisterRoutes(r.Group("/api/v1"), h)
	return r
}

// #344: the shop's own WhatsApp number, for the confirmation links.
func TestSetWhatsAppShopNumberHandler(t *testing.T) {
	s := &stubSetShopNumber{}
	w := doRequest(shopNumberRouter(s), http.MethodPost, "/api/v1/integrations/connections/conn-1/whatsapp-number", map[string]any{"phone": "+31 20 1234567"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, [2]string{"conn-1", "+31 20 1234567"}, [2]string{s.id, s.phone})
	assert.Contains(t, w.Body.String(), `"whatsapp_shop_phone_e164":"31201234567"`)

	for _, c := range []struct {
		err    error
		status int
	}{
		{customersDomain.ErrInvalidPhone, http.StatusUnprocessableEntity},
		{integrationsDomain.ErrNotWhatsAppConnection, http.StatusUnprocessableEntity},
		{integrationsDomain.ErrConnectionNotFound, http.StatusNotFound},
	} {
		w := doRequest(shopNumberRouter(&stubSetShopNumber{err: c.err}), http.MethodPost, "/api/v1/integrations/connections/conn-1/whatsapp-number", map[string]any{"phone": "x"})
		assert.Equal(t, c.status, w.Code, c.err.Error())
	}
}
