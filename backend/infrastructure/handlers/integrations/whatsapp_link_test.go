package integrations_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	integrationshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/integrations"
)

type stubGetWhatsAppLink struct {
	out *appintegrations.WhatsAppLinkView
	err error
}

func (s *stubGetWhatsAppLink) Execute(context.Context, string) (*appintegrations.WhatsAppLinkView, error) {
	return s.out, s.err
}

type stubSetGatewayKey struct {
	id, key string
	err     error
}

func (s *stubSetGatewayKey) Execute(_ context.Context, id, key string) (*integrationsDomain.Connection, error) {
	s.id, s.key = id, key
	if s.err != nil {
		return nil, s.err
	}
	return &integrationsDomain.Connection{ID: id, Provider: integrationsDomain.ProviderWhatsApp, WhatsAppGatewayAdminKeyEncrypted: "enc:" + key}, nil
}

func whatsAppLinkRouter(get *stubGetWhatsAppLink, set *stubSetGatewayKey) *gin.Engine {
	h := newWebhookAdminTestHandler(&stubSetWebhookSecret{}, &stubListWebhookFallbackEvents{}, &stubRetryWebhookFallbackEvent{}, &stubAbandonWebhookFallbackEvent{},
		&stubAbandonAllWebhookFallbackEvents{}, &stubSetWhatsAppTestMode{}, &stubSetWhatsAppAIParsing{}, &stubUpdateWhatsAppCredentials{}).
		WithWhatsAppLink(get, set)
	r := gin.New()
	integrationshandler.RegisterRoutes(r.Group("/api/v1"), h)
	return r
}

func TestGetWhatsAppLinkHandler(t *testing.T) {
	saved := "31699999999"
	get := &stubGetWhatsAppLink{out: &appintegrations.WhatsAppLinkView{
		Link:        integrationsDomain.WhatsAppLink{State: integrationsDomain.WhatsAppLinkLinked, LinkedNumber: "31612345678"},
		SavedNumber: &saved, NumberDiffers: true, AdminKeySet: true,
	}}
	w := doRequest(whatsAppLinkRouter(get, &stubSetGatewayKey{}), http.MethodGet, "/api/v1/integrations/connections/conn-1/whatsapp-link", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	for _, want := range []string{`"state":"linked"`, `"linked_phone_e164":"31612345678"`, `"saved_phone_e164":"31699999999"`,
		`"number_differs":true`, `"can_fill":false`, `"admin_key_set":true`, `"admin_key_refused":false`} {
		assert.Contains(t, w.Body.String(), want)
	}

	for _, c := range []struct {
		err    error
		status int
	}{
		{integrationsDomain.ErrNotWhatsAppConnection, http.StatusUnprocessableEntity},
		{integrationsDomain.ErrConnectionNotFound, http.StatusNotFound},
	} {
		w := doRequest(whatsAppLinkRouter(&stubGetWhatsAppLink{err: c.err}, &stubSetGatewayKey{}), http.MethodGet, "/api/v1/integrations/connections/conn-1/whatsapp-link", nil)
		assert.Equal(t, c.status, w.Code, c.err.Error())
	}
}

func TestGetWhatsAppLinkHandler_unlinkedShowsTheReasonAndNoNumber(t *testing.T) {
	get := &stubGetWhatsAppLink{out: &appintegrations.WhatsAppLinkView{
		Link: integrationsDomain.WhatsAppLink{State: integrationsDomain.WhatsAppLinkUnlinked, Reason: "401: logged out from another device"},
	}}
	w := doRequest(whatsAppLinkRouter(get, &stubSetGatewayKey{}), http.MethodGet, "/api/v1/integrations/connections/conn-1/whatsapp-link", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"reason":"401: logged out from another device"`)
	assert.NotContains(t, w.Body.String(), "linked_phone_e164")
}

// The answer only says a key is set, never the key.
func TestSetWhatsAppGatewayKeyHandler(t *testing.T) {
	set := &stubSetGatewayKey{}
	w := doRequest(whatsAppLinkRouter(&stubGetWhatsAppLink{}, set), http.MethodPost, "/api/v1/integrations/connections/conn-1/whatsapp-gateway-key", map[string]any{"admin_key": "admin-secret"})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, [2]string{"conn-1", "admin-secret"}, [2]string{set.id, set.key})
	assert.Contains(t, w.Body.String(), `"whatsapp_gateway_admin_key_set":true`)
	assert.NotContains(t, w.Body.String(), "admin-secret")

	w = doRequest(whatsAppLinkRouter(&stubGetWhatsAppLink{}, &stubSetGatewayKey{err: integrationsDomain.ErrNotWhatsAppConnection}), http.MethodPost,
		"/api/v1/integrations/connections/conn-1/whatsapp-gateway-key", map[string]any{"admin_key": "k"})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}
