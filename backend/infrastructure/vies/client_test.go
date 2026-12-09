package vies_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/lookups"
	"github.com/adirkuhn/commerceos/infrastructure/vies"
)

func standIn(t *testing.T, status int, body string, seen *string) *vies.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			*seen = r.Method + " " + r.URL.Path + "?" + r.URL.RawQuery
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return &vies.Client{BaseURL: srv.URL, HTTP: srv.Client()}
}

func number(t *testing.T, s string) lookups.VATNumber {
	t.Helper()
	v, err := lookups.ParseVATNumber(s)
	require.NoError(t, err)
	return v
}

func TestCheck_Valid_SendsOnlyTheNumber(t *testing.T) {
	var seen string
	c := standIn(t, http.StatusOK, `{"isValid":true,"requestDate":"2026-12-05T10:00:00.000Z","userError":"VALID",
		"name":"EXAMPLE SHOP B.V.","address":"\nVOORBEELDSTRAAT 00001\n1234AB AMSTERDAM\n","requestIdentifier":"","vatNumber":"123456782B01"}`, &seen)

	a, err := c.Check(context.Background(), number(t, "NL123456782B01"))
	require.NoError(t, err)
	assert.Equal(t, "GET /ms/NL/vat/123456782B01?", seen)
	assert.True(t, a.Valid)
	assert.Equal(t, "EXAMPLE SHOP B.V.", a.Name)
	assert.Contains(t, a.Address, "VOORBEELDSTRAAT")
}

func TestCheck_GreeceGoesAsEL(t *testing.T) {
	var seen string
	c := standIn(t, http.StatusOK, `{"isValid":false,"userError":"INVALID"}`, &seen)
	a, err := c.Check(context.Background(), number(t, "GR123456789"))
	require.NoError(t, err)
	assert.Equal(t, "GET /ms/EL/vat/123456789?", seen)
	assert.False(t, a.Valid)
}

func TestCheck_MemberStateDown_IsUnavailable(t *testing.T) {
	for _, userError := range []string{"MS_UNAVAILABLE", "MS_MAX_CONCURRENT_REQ", "TIMEOUT", "SERVICE_UNAVAILABLE"} {
		c := standIn(t, http.StatusOK, `{"isValid":false,"userError":"`+userError+`"}`, nil)
		_, err := c.Check(context.Background(), number(t, "DE123456789"))
		assert.ErrorIs(t, err, lookups.ErrVIESUnavailable, userError)
	}
}

func TestCheck_InvalidInput_IsAnInvalidNumber(t *testing.T) {
	c := standIn(t, http.StatusOK, `{"isValid":false,"userError":"INVALID_INPUT"}`, nil)
	_, err := c.Check(context.Background(), number(t, "DE12"))
	assert.ErrorIs(t, err, lookups.ErrVATNumberInvalid)

	c = standIn(t, http.StatusBadRequest, `{"actionSucceed":false,"errorWrappers":[{"error":"INVALID_INPUT"}]}`, nil)
	_, err = c.Check(context.Background(), number(t, "DE12"))
	assert.ErrorIs(t, err, lookups.ErrVATNumberInvalid)
}

func TestCheck_ServerTrouble_IsUnavailable(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{http.StatusInternalServerError, `{}`},
		{http.StatusServiceUnavailable, `<html>down</html>`},
		{http.StatusOK, `not json`},
		{http.StatusBadRequest, `{"actionSucceed":false,"errorWrappers":[{"error":"MS_UNAVAILABLE"}]}`},
	} {
		c := standIn(t, tc.status, tc.body, nil)
		_, err := c.Check(context.Background(), number(t, "DE123456789"))
		assert.ErrorIs(t, err, lookups.ErrVIESUnavailable, "%d %s", tc.status, tc.body)
	}

	c := &vies.Client{BaseURL: "http://127.0.0.1:1", HTTP: http.DefaultClient}
	_, err := c.Check(context.Background(), number(t, "DE123456789"))
	assert.ErrorIs(t, err, lookups.ErrVIESUnavailable)
}
