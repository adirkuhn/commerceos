package customers_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	customerhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customers"
)

type stubSetPreference struct {
	id, channel string
	err         error
}

func (s *stubSetPreference) Execute(_ context.Context, id, channel, _ string) (*customersDomain.Customer, error) {
	s.id, s.channel = id, channel
	if s.err != nil {
		return nil, s.err
	}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return &customersDomain.Customer{ID: id, FirstName: "Ana", PhoneE164: "31612345678", PhoneConfirmedAt: &at,
		TrackingChannel: customersDomain.TrackingChannel(channel)}, nil
}

type stubContactChanges struct {
	list []customersDomain.ContactChange
	err  error
}

func (s *stubContactChanges) Execute(_ context.Context, _ string) ([]customersDomain.ContactChange, error) {
	return s.list, s.err
}

func contactRouter(set *stubSetPreference, list *stubContactChanges) *gin.Engine {
	h := customerhandler.NewHandler(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, &stubDeleteCustomer{},
		&stubListCustomerWhatsAppMessages{}, &stubGetCustomer{}).WithContactPreferences(set, list)
	r := gin.New()
	gencustomers.RegisterHandlers(r.Group("/api/v1"), h)
	return r
}

// #344: staff set how a customer is told about shipments.
func TestSetCustomerContactPreference(t *testing.T) {
	set := &stubSetPreference{}
	w := doRequest(contactRouter(set, &stubContactChanges{}), http.MethodPut, "/api/v1/customers/"+candidateID+"/contact-preference",
		map[string]any{"tracking_channel": "whatsapp"})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, candidateID, set.id)
	assert.Equal(t, "whatsapp", set.channel)
	var body struct {
		Data gencustomers.Customer `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, gencustomers.TrackingChannel("whatsapp"), body.Data.TrackingChannel)
	assert.True(t, body.Data.WhatsappConfirmed)
	assert.Equal(t, "31612345678", body.Data.WhatsappNumber)
}

func TestSetCustomerContactPreference_errors(t *testing.T) {
	path := "/api/v1/customers/" + candidateID + "/contact-preference"
	w := doRequest(contactRouter(&stubSetPreference{err: fmt.Errorf("x: %w", customersDomain.ErrInvalidTrackingChannel)}, &stubContactChanges{}),
		http.MethodPut, path, map[string]any{"tracking_channel": "sms"})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())

	w = doRequest(contactRouter(&stubSetPreference{err: fmt.Errorf("x: %w", customersDomain.ErrCustomerNotFound)}, &stubContactChanges{}),
		http.MethodPut, path, map[string]any{"tracking_channel": "email"})
	assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())

	set := &stubSetPreference{}
	w = doRequest(contactRouter(set, &stubContactChanges{}), http.MethodPut, path, "not json")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	assert.Empty(t, set.id)
}

func TestListCustomerContactChanges(t *testing.T) {
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	list := &stubContactChanges{list: []customersDomain.ContactChange{{ID: "ch-1", Field: "tracking_channel", OldValue: "email", NewValue: "both", Actor: "user-1", CreatedAt: at}}}
	w := doRequest(contactRouter(&stubSetPreference{}, list), http.MethodGet, "/api/v1/customers/"+candidateID+"/contact-changes", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":[{"id":"ch-1","field":"tracking_channel","old_value":"email","new_value":"both","actor":"user-1","created_at":"2026-12-02T10:00:00Z"}],"error":null}`, w.Body.String())

	w = doRequest(contactRouter(&stubSetPreference{}, &stubContactChanges{err: customersDomain.ErrCustomerNotFound}), http.MethodGet, "/api/v1/customers/"+candidateID+"/contact-changes", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}
