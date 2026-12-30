package channelcontacts_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genchannel "github.com/adirkuhn/commerceos/api/channelcontacts"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	apikeysDomain "github.com/adirkuhn/commerceos/domain/apikeys"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/channelcontacts"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type keys map[string]apikeysDomain.ResolvedAPIKey

func (k keys) Execute(_ context.Context, key string) (apikeysDomain.ResolvedAPIKey, error) {
	r, ok := k[key]
	if !ok {
		return r, apikeysDomain.ErrNotFound
	}
	return r, nil
}

type stubContacts struct {
	calls  []string
	tenant string
	err    error
	view   appcustomers.ContactView
	link   *appcustomers.PhoneLink
}

func (s *stubContacts) note(ctx context.Context, call string) error {
	s.calls = append(s.calls, call)
	s.tenant = tenant.IDFromContext(ctx)
	return s.err
}
func (s *stubContacts) Read(ctx context.Context, email string) (appcustomers.ContactView, error) {
	return s.view, s.note(ctx, "read "+email)
}
func (s *stubContacts) SetTracking(ctx context.Context, email, channel, actor string) error {
	return s.note(ctx, "tracking "+email+" "+channel+" "+actor)
}
func (s *stubContacts) RequestEmailChange(ctx context.Context, email, newEmail, actor string) error {
	return s.note(ctx, "email "+email+" "+newEmail+" "+actor)
}
func (s *stubContacts) SendWhatsAppLink(ctx context.Context, req appcustomers.LinkRequest) error {
	return s.note(ctx, "link "+linkCall(req))
}
func (s *stubContacts) WhatsAppLink(ctx context.Context, req appcustomers.LinkRequest) (*appcustomers.PhoneLink, error) {
	err := s.note(ctx, "return "+linkCall(req))
	return s.link, err
}

func linkCall(req appcustomers.LinkRequest) string {
	external := ""
	if req.ExternalOrderID != "" {
		external = "#" + req.ExternalOrderID
	}
	return strings.Join(strings.Fields(req.Email+" "+req.OrderNumber+" "+external+" "+req.TrackingChannel), " ")
}
func (s *stubContacts) StopWhatsApp(ctx context.Context, email, actor string) error {
	return s.note(ctx, "stop "+email+" "+actor)
}

var shopKeys = keys{
	"server-key":     {TenantID: "t-1", Kind: apikeysDomain.KindServer},
	"storefront-key": {TenantID: "t-1", Kind: apikeysDomain.KindStorefront},
}

func newRouter(t *testing.T, s *stubContacts, limit int) *gin.Engine {
	t.Helper()
	spec, err := genchannel.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.OpenAPIValidator(spec))
	handler.Register(g, s, shopKeys, middleware.NewIPRateLimiter(limit, time.Minute))
	return r
}

func call(r *gin.Engine, key, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/channel/v1/contacts/"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// #344: a shop's server reads and changes its signed-in customer's
// contact choices, as that key's shop.
func TestChannelContacts_routes(t *testing.T) {
	s := &stubContacts{view: appcustomers.ContactView{TrackingChannel: customersDomain.TrackingBoth, WhatsAppConfirmed: true}}
	r := newRouter(t, s, 100)

	w := call(r, "server-key", "lookup", `{"email":"ana@example.com"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"tracking_channel":"both","whatsapp_confirmed":true}}`, w.Body.String())
	assert.Equal(t, "t-1", s.tenant)

	for path, body := range map[string]string{
		"tracking":       `{"email":"ana@example.com","tracking_channel":"whatsapp"}`,
		"email-changes":  `{"email":"ana@example.com","new_email":"ana@new.example"}`,
		"whatsapp-links": `{"email":"ana@example.com"}`,
		"whatsapp-stop":  `{"email":"ana@example.com"}`,
	} {
		w := call(r, "server-key", path, body)
		require.Equal(t, http.StatusAccepted, w.Code, path+": "+w.Body.String())
		assert.JSONEq(t, `{"data":{"accepted":true}}`, w.Body.String())
	}
	assert.ElementsMatch(t, []string{
		"read ana@example.com",
		"tracking ana@example.com whatsapp customer:shop",
		"email ana@example.com ana@new.example customer:shop",
		"link ana@example.com",
		"stop ana@example.com customer:shop",
	}, s.calls)
}

func TestChannelContacts_keys(t *testing.T) {
	s := &stubContacts{}
	r := newRouter(t, s, 100)
	for _, key := range []string{"", "wrong"} {
		w := call(r, key, "lookup", `{"email":"ana@example.com"}`)
		assert.Equal(t, http.StatusUnauthorized, w.Code, key)
	}
	w := call(r, "storefront-key", "lookup", `{"email":"ana@example.com"}`)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "API_KEY_SERVER_ONLY")
	assert.Empty(t, s.calls)
}

func TestChannelContacts_refusals(t *testing.T) {
	s := &stubContacts{}
	r := newRouter(t, s, 100)
	assert.Equal(t, http.StatusBadRequest, call(r, "server-key", "tracking", `{"email":"ana@example.com","tracking_channel":"pigeon"}`).Code)
	assert.Equal(t, http.StatusBadRequest, call(r, "server-key", "lookup", `{"email":"ana@example.com","name":"Ana"}`).Code, "no unknown fields")

	for err, status := range map[error]int{
		customersDomain.ErrInvalidEmail:              http.StatusUnprocessableEntity,
		customersDomain.ErrWhatsAppShopNumberMissing: http.StatusUnprocessableEntity,
		errors.New("db down"):                        http.StatusInternalServerError,
	} {
		s.err = err
		w := call(r, "server-key", "whatsapp-links", `{"email":"ana@example.com"}`)
		assert.Equal(t, status, w.Code, err.Error())
		assert.NotContains(t, w.Body.String(), "db down")
	}
}

func TestChannelContacts_limitedPerShop(t *testing.T) {
	r := newRouter(t, &stubContacts{}, 1)
	assert.Equal(t, http.StatusOK, call(r, "server-key", "lookup", `{"email":"ana@example.com"}`).Code)
	assert.Equal(t, http.StatusTooManyRequests, call(r, "server-key", "lookup", `{"email":"ana@example.com"}`).Code)
}

// #374: with delivery "return" a shop's server gets the link itself, not
// cached; nothing is emailed (the email path is not called).
func TestChannelContacts_returnsTheLink(t *testing.T) {
	expires := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	s := &stubContacts{link: &appcustomers.PhoneLink{URL: "https://wa.me/31201234567?text=CONFIRM-ABCD2345", ExpiresAt: expires}}
	r := newRouter(t, s, 100)

	w := call(r, "server-key", "whatsapp-links", `{"email":"ana@example.com","delivery":"return","order_number":"1001","tracking_channel":"both"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"url":"https://wa.me/31201234567?text=CONFIRM-ABCD2345","expires_at":"2026-12-30T10:00:00Z"}}`, w.Body.String())
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	assert.Equal(t, []string{"return ana@example.com 1001 both"}, s.calls)
	assert.Equal(t, "t-1", s.tenant)
}

// #384: the shop's own id of an order not here yet comes along, to read
// that order from the shop by; too long an id is refused by the contract.
func TestChannelContacts_passesTheShopsOrderID(t *testing.T) {
	s := &stubContacts{}
	r := newRouter(t, s, 100)

	w := call(r, "server-key", "whatsapp-links", `{"email":"ana@example.com","delivery":"return","order_number":"CB-7","external_order_id":"912"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"return ana@example.com CB-7 #912"}, s.calls)
	long := `{"email":"ana@example.com","delivery":"return","order_number":"CB-7","external_order_id":"` + strings.Repeat("9", 65) + `"}`
	assert.Equal(t, http.StatusBadRequest, call(r, "server-key", "whatsapp-links", long).Code)
}

func TestChannelContacts_returnsNoLinkForNoCustomer(t *testing.T) {
	s := &stubContacts{}
	r := newRouter(t, s, 100)
	w := call(r, "server-key", "whatsapp-links", `{"email":"who@example.com","delivery":"return"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"url":null,"expires_at":null}}`, w.Body.String())
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
}

// The default, and delivery "email", stay as they were: 202 and an email.
func TestChannelContacts_emailDeliveryIsTheDefault(t *testing.T) {
	s := &stubContacts{}
	r := newRouter(t, s, 100)
	for _, body := range []string{`{"email":"ana@example.com"}`, `{"email":"ana@example.com","delivery":"email","tracking_channel":"whatsapp"}`} {
		w := call(r, "server-key", "whatsapp-links", body)
		require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
		assert.JSONEq(t, `{"data":{"accepted":true}}`, w.Body.String())
		assert.NotContains(t, w.Body.String(), "wa.me")
	}
	assert.Equal(t, []string{"link ana@example.com", "link ana@example.com whatsapp"}, s.calls)
}

// A storefront key never gets a link (nor any of this API); a missing or
// wrong key gets the same 401.
func TestChannelContacts_returnModeKeys(t *testing.T) {
	s := &stubContacts{link: &appcustomers.PhoneLink{URL: "https://wa.me/x"}}
	r := newRouter(t, s, 100)
	body := `{"email":"ana@example.com","delivery":"return"}`
	w := call(r, "storefront-key", "whatsapp-links", body)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "API_KEY_SERVER_ONLY")
	assert.NotContains(t, w.Body.String(), "wa.me")
	missing, wrong := call(r, "", "whatsapp-links", body), call(r, "wrong", "whatsapp-links", body)
	assert.Equal(t, http.StatusUnauthorized, missing.Code)
	assert.Equal(t, missing.Code, wrong.Code)
	assert.Empty(t, s.calls)
}

func TestChannelContacts_returnModeRefusals(t *testing.T) {
	s := &stubContacts{}
	r := newRouter(t, s, 100)
	assert.Equal(t, http.StatusBadRequest, call(r, "server-key", "whatsapp-links", `{"email":"ana@example.com","delivery":"sms"}`).Code)
	assert.Equal(t, http.StatusBadRequest, call(r, "server-key", "whatsapp-links", `{"email":"ana@example.com","tracking_channel":"email"}`).Code,
		"email alone needs no WhatsApp link")

	for err, want := range map[error]struct {
		status int
		code   string
	}{
		customersDomain.ErrWhatsAppShopNumberMissing: {http.StatusUnprocessableEntity, "CUSTOMER_WHATSAPP_SHOP_NUMBER_MISSING"},
		customersDomain.ErrWhatsAppNotConnected:      {http.StatusUnprocessableEntity, "CUSTOMER_WHATSAPP_NOT_CONNECTED"},
		customersDomain.ErrPhoneLinkRateLimited:      {http.StatusTooManyRequests, "CUSTOMER_PHONE_LINK_RATE_LIMITED"},
	} {
		s.err = err
		w := call(r, "server-key", "whatsapp-links", `{"email":"ana@example.com","delivery":"return"}`)
		assert.Equal(t, want.status, w.Code, err.Error())
		assert.Contains(t, w.Body.String(), want.code)
		assert.NotContains(t, w.Body.String(), "wa.me")
	}
}
