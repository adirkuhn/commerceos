package inventory_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	geninventory "github.com/adirkuhn/commerceos/api/inventory"
	appinventory "github.com/adirkuhn/commerceos/application/inventory"
	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubDiscardPhoto struct {
	out   *appinventory.DiscardPhoto
	err   error
	gotID string
}

func (s *stubDiscardPhoto) Execute(_ context.Context, id string) (*appinventory.DiscardPhoto, error) {
	s.gotID = id
	return s.out, s.err
}

const discardID = "3f1c2b4a-5d6e-4f70-8a9b-0c1d2e3f4a5b"
const discardPhotoPath = "/api/v1/inventory/discards/" + discardID + "/photo"

func discardPhotoRouter(photo *stubDiscardPhoto) *gin.Engine {
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(recordJWTSecret)))
	geninventory.RegisterHandlers(g, newRecordHandler(&recordStubs{}).WithDiscardPhotos(photo))
	return r
}

func TestGetDiscardPhoto_sendsThePhotoSandboxed(t *testing.T) {
	photo := &stubDiscardPhoto{out: &appinventory.DiscardPhoto{ContentType: "image/png", Data: []byte("\x89PNG")}}

	w := getRecord(discardPhotoRouter(photo), discardPhotoPath, recordBearer(t, middleware.RoleCustomerUser))

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, discardID, photo.gotID)
	assert.Equal(t, "image/png", w.Header().Get("Content-Type"))
	assert.Equal(t, "sandbox", w.Header().Get("Content-Security-Policy"))
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	assert.Contains(t, w.Header().Get("Content-Disposition"), "inline")
	assert.Equal(t, "\x89PNG", w.Body.String())
}

func TestGetDiscardPhoto_needsASignedInUser(t *testing.T) {
	w := getRecord(discardPhotoRouter(&stubDiscardPhoto{}), discardPhotoPath, "")
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestGetDiscardPhoto_noPhotoIs404(t *testing.T) {
	w := getRecord(discardPhotoRouter(&stubDiscardPhoto{err: invDomain.ErrDiscardPhotoNotFound}), discardPhotoPath, recordBearer(t, middleware.RoleCustomerOwner))
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "DISCARD_PHOTO_NOT_FOUND")
}

func TestGetDiscardPhoto_storageFailureIs500(t *testing.T) {
	w := getRecord(discardPhotoRouter(&stubDiscardPhoto{err: errors.New("bucket down")}), discardPhotoPath, recordBearer(t, middleware.RoleCustomerOwner))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}
