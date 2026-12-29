package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func newSlowRouter(threshold, took time.Duration) *gin.Engine {
	r := gin.New()
	r.Use(middleware.SlowRequestLogger(threshold))
	r.GET("/packing-queue", func(c *gin.Context) {
		time.Sleep(took)
		c.Status(http.StatusTeapot)
	})
	r.GET("/file-links/:ticket/:name", func(c *gin.Context) {
		time.Sleep(took)
		c.Status(http.StatusOK)
	})
	return r
}

func TestSlowRequestLogger_logsASlowRequestWithStatusAndDuration(t *testing.T) {
	router := newSlowRouter(10*time.Millisecond, 30*time.Millisecond)
	out := captureLog(t, func() {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/packing-queue?per_page=100&view=regular", nil))
	})
	require.Contains(t, out, "slow request: GET /packing-queue?per_page=100&view=regular status=418 took=")
	assert.Regexp(t, `took=\d+ms`, out)
}

func TestSlowRequestLogger_quietForAFastRequest(t *testing.T) {
	router := newSlowRouter(time.Second, 0)
	out := captureLog(t, func() {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/packing-queue", nil))
	})
	assert.Empty(t, out)
}

func TestSlowRequestLogger_redactsAFileLinksTicket(t *testing.T) {
	router := newSlowRouter(time.Millisecond, 5*time.Millisecond)
	out := captureLog(t, func() {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/file-links/secret-ticket/a.pdf", nil))
	})
	assert.NotContains(t, out, "secret-ticket")
	assert.Contains(t, out, "/file-links/<redacted>")
}
