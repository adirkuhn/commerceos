package emailchangeonline_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genonline "github.com/adirkuhn/commerceos/api/emailchangeonline"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/emailchangeonline"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubConfirm struct {
	token string
	err   error
}

func (s *stubConfirm) Execute(_ context.Context, token string) error {
	s.token = token
	return s.err
}

const token = "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"

func serve(t *testing.T, s *stubConfirm, limit int, path string) *httptest.ResponseRecorder {
	t.Helper()
	spec, err := genonline.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.OpenAPIValidator(spec))
	handler.Register(g, s, middleware.NewIPRateLimiter(limit, time.Minute))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
	return w
}

// #344: the customer confirms a new address with the link's token; the
// answer tells nothing about the customer or the addresses.
func TestConfirmEmailChange(t *testing.T) {
	s := &stubConfirm{}
	w := serve(t, s, 10, "/api/v1/public/email-changes/"+token+"/confirm")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, token, s.token)
	assert.JSONEq(t, `{"data":{"status":"confirmed"}}`, w.Body.String())

	for _, c := range []struct {
		err    error
		status int
	}{
		{customersDomain.ErrEmailChangeNotFound, http.StatusNotFound},
		{customersDomain.ErrEmailChangeExpired, http.StatusConflict},
		{customersDomain.ErrEmailChangeNotPending, http.StatusConflict},
	} {
		w := serve(t, &stubConfirm{err: c.err}, 10, "/api/v1/public/email-changes/"+token+"/confirm")
		assert.Equal(t, c.status, w.Code, c.err.Error())
		assert.NotContains(t, w.Body.String(), "@")
	}
	assert.Equal(t, http.StatusBadRequest, serve(t, &stubConfirm{}, 10, "/api/v1/public/email-changes/short/confirm").Code, "a token is 20+ characters")
}

func TestConfirmEmailChange_rateLimited(t *testing.T) {
	spec, err := genonline.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.OpenAPIValidator(spec))
	handler.Register(g, &stubConfirm{err: customersDomain.ErrEmailChangeNotFound}, middleware.NewIPRateLimiter(1, time.Minute))
	codes := []int{}
	for range 2 {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/public/email-changes/"+token+"/confirm", nil))
		codes = append(codes, w.Code)
	}
	assert.Equal(t, []int{http.StatusNotFound, http.StatusTooManyRequests}, codes, "guessing tokens is slowed down")
}
