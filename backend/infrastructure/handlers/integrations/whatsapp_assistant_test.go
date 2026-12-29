package integrations_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	integrationshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/integrations"
)

type stubSetWhatsAppAssistant struct {
	id      string
	enabled bool
	err     error
}

func (s *stubSetWhatsAppAssistant) Execute(_ context.Context, id string, enabled bool) (*integrationsDomain.Connection, error) {
	s.id, s.enabled = id, enabled
	if s.err != nil {
		return nil, s.err
	}
	return &integrationsDomain.Connection{ID: id, Provider: integrationsDomain.ProviderWhatsApp, WhatsAppAssistantEnabled: enabled}, nil
}

func whatsAppAssistantRouter(s *stubSetWhatsAppAssistant) *gin.Engine {
	h := newWebhookAdminTestHandler(&stubSetWebhookSecret{}, &stubListWebhookFallbackEvents{}, &stubRetryWebhookFallbackEvent{}, &stubAbandonWebhookFallbackEvent{},
		&stubAbandonAllWebhookFallbackEvents{}, &stubSetWhatsAppTestMode{}, &stubSetWhatsAppAIParsing{}, &stubUpdateWhatsAppCredentials{}).
		WithWhatsAppAssistant(s)
	r := gin.New()
	integrationshandler.RegisterRoutes(r.Group("/api/v1"), h)
	return r
}

// #379: the WhatsApp assistant switch.
func TestSetWhatsAppAssistantHandler(t *testing.T) {
	const path = "/api/v1/integrations/connections/conn-1/whatsapp-assistant"
	s := &stubSetWhatsAppAssistant{}
	w := doRequest(whatsAppAssistantRouter(s), http.MethodPost, path, map[string]any{"enabled": true})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "conn-1", s.id)
	assert.True(t, s.enabled)
	assert.Contains(t, w.Body.String(), `"whatsapp_assistant_enabled":true`)

	for _, c := range []struct {
		err    error
		status int
	}{
		{integrationsDomain.ErrNotWhatsAppConnection, http.StatusUnprocessableEntity},
		{integrationsDomain.ErrConnectionNotFound, http.StatusNotFound},
	} {
		w := doRequest(whatsAppAssistantRouter(&stubSetWhatsAppAssistant{err: c.err}), http.MethodPost, path, map[string]any{"enabled": false})
		assert.Equal(t, c.status, w.Code, c.err.Error())
	}
}
