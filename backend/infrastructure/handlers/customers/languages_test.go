package customers_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	customerhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customers"
)

type stubLanguages struct {
	ids      []string
	language string
	changed  []string
	err      error
}

func (s *stubLanguages) Set(_ context.Context, ids []string, language string) ([]string, error) {
	s.ids, s.language = ids, language
	return s.changed, s.err
}

func languagesRouter(s *stubLanguages) *gin.Engine {
	h := customerhandler.NewHandler(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, &stubDeleteCustomer{},
		&stubListCustomerWhatsAppMessages{}, &stubGetCustomer{}).WithLanguages(s)
	r := gin.New()
	gencustomers.RegisterHandlers(r.Group("/api/v1"), h)
	return r
}

func TestSetCustomerLanguages(t *testing.T) {
	s := &stubLanguages{changed: []string{candidateID}}
	w := doRequest(languagesRouter(s), http.MethodPost, "/api/v1/customers/bulk/language",
		map[string]any{"customer_ids": []string{candidateID, otherID}, "language": "nl"})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{candidateID, otherID}, s.ids)
	assert.Equal(t, "nl", s.language)
	assert.JSONEq(t, fmt.Sprintf(`{"data":{"customer_ids":[%q]},"error":null}`, candidateID), w.Body.String())
}

func TestSetCustomerLanguages_emptyIsTheShopsLanguage(t *testing.T) {
	s := &stubLanguages{}
	w := doRequest(languagesRouter(s), http.MethodPost, "/api/v1/customers/bulk/language",
		map[string]any{"customer_ids": []string{candidateID}, "language": ""})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "", s.language)
	assert.JSONEq(t, `{"data":{"customer_ids":[]},"error":null}`, w.Body.String())
}

func TestSetCustomerLanguages_needsCustomers(t *testing.T) {
	s := &stubLanguages{}
	w := doRequest(languagesRouter(s), http.MethodPost, "/api/v1/customers/bulk/language", map[string]any{"customer_ids": []string{}, "language": "nl"})

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	assert.Nil(t, s.ids)
}

func TestSetCustomerLanguages_unknownLanguageIs422(t *testing.T) {
	s := &stubLanguages{err: fmt.Errorf("setCustomerLanguages: %w", customersDomain.ErrInvalidDocumentLanguage)}
	w := doRequest(languagesRouter(s), http.MethodPost, "/api/v1/customers/bulk/language",
		map[string]any{"customer_ids": []string{candidateID}, "language": "de"})

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "CUSTOMER_INVALID_DOCUMENT_LANGUAGE")
}
