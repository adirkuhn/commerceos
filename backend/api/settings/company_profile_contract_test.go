package settings_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/stretchr/testify/require"

	gensettings "github.com/adirkuhn/commerceos/api/settings"
)

func companyProfileBody() map[string]any {
	return map[string]any{
		"legal_name": "Example Shop B.V.", "trading_name": "", "vat_number": "", "chamber_of_commerce": "",
		"email": "", "phone": "", "iban": "", "bank_account_name": "", "bic": "", "website": "", "legal_form": "",
		"establishment_number": "", "small_business_scheme": false,
		"address": map[string]any{"street": "", "house_number": "", "postal_code": "", "city": "", "country": "NL"},
	}
}

func validatePut(t *testing.T, body map[string]any) error {
	t.Helper()
	spec, err := gensettings.GetSpec()
	require.NoError(t, err)
	spec.Servers = nil
	router, err := gorillamux.NewRouter(spec)
	require.NoError(t, err)
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest("PUT", "/settings/company-profile", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	route, params, err := router.FindRoute(req)
	require.NoError(t, err)
	return openapi3filter.ValidateRequest(context.Background(), &openapi3filter.RequestValidationInput{
		Request: req, PathParams: params, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
	})
}

// A PUT replaces the whole profile, so a field left out is refused
// instead of being saved as empty.
func TestCompanyProfilePut_refusesAFieldLeftOut(t *testing.T) {
	require.NoError(t, validatePut(t, companyProfileBody()))
	for _, field := range []string{"bic", "website", "legal_form", "establishment_number", "small_business_scheme", "bank_account_name"} {
		body := companyProfileBody()
		delete(body, field)
		err := validatePut(t, body)
		require.Error(t, err, field)
		require.Contains(t, err.Error(), field)
	}
}
