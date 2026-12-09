package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubModules struct {
	on  bool
	err error
	got settingsDomain.Module
}

func (s *stubModules) Enabled(_ context.Context, id settingsDomain.Module) (bool, error) {
	s.got = id
	return s.on, s.err
}

func moduleRouter(checker middleware.ModuleChecker, tenantID string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if tenantID != "" {
			c.Request = c.Request.WithContext(tenant.WithTenantID(c.Request.Context(), tenantID))
		}
	})
	r.GET("/x", middleware.RequireModule(checker, settingsDomain.ModuleReports), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	return r
}

func serve(r *gin.Engine) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	return w
}

func TestRequireModule_on(t *testing.T) {
	m := &stubModules{on: true}
	w := serve(moduleRouter(m, "tenant-1"))

	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, settingsDomain.ModuleReports, m.got)
}

func TestRequireModule_offIsNotFound(t *testing.T) {
	w := serve(moduleRouter(&stubModules{on: false}, "tenant-1"))

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "MODULE_OFF")
}

func TestRequireModule_errorIsNotLeaked(t *testing.T) {
	w := serve(moduleRouter(&stubModules{err: errors.New("secret db detail")}, "tenant-1"))

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "secret")
}

func TestRequireModule_noTenantPasses(t *testing.T) {
	m := &stubModules{on: false}
	w := serve(moduleRouter(m, ""))

	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Empty(t, m.got)
}
