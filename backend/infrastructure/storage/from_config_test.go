package storage

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/internal/config"
)

func TestFromConfig_local(t *testing.T) {
	root := t.TempDir()
	s, err := FromConfig(config.Config{StorageDriver: "local", MediaUploadDir: filepath.Join(root, "uploads"), MediaPrivateDir: filepath.Join(root, "uploads-private"), PublicAPIBaseURL: "https://api.example.com"})
	require.NoError(t, err)
	assert.IsType(t, &LocalStorage{}, s.Public)
	assert.IsType(t, &PrivateStorage{}, s.Private)
	assert.IsType(t, &localMover{}, s.Mover)

	ref, err := s.Private.Save(context.Background(), tenantA, "x.pdf", bytes.NewReader([]byte("%PDF")))
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(root, "uploads-private", strings.TrimPrefix(ref, PrivateRefPrefix)))
	assert.NoError(t, err, "private files go to the private directory")
	entries, _ := os.ReadDir(filepath.Join(root, "uploads"))
	assert.Empty(t, entries, "nothing lands in the served directory")
}

func TestFromConfig_localRefusesAPrivateDirectoryInsideThePublicOne(t *testing.T) {
	root := t.TempDir()
	for _, private := range []string{root, filepath.Join(root, "private"), ""} {
		_, err := FromConfig(config.Config{StorageDriver: "local", MediaUploadDir: root, MediaPrivateDir: private, PublicAPIBaseURL: "https://api.example.com"})
		assert.Error(t, err, private)
	}
}

func TestFromConfig_s3NeedsEverySetting(t *testing.T) {
	_, err := FromConfig(config.Config{StorageDriver: "s3", S3Endpoint: "s3.example.com"})
	assert.Error(t, err)
}

func s3Config() config.Config {
	return config.Config{StorageDriver: "s3", S3Endpoint: "s3.example.com", S3AccessKeyID: "k", S3SecretAccessKey: "s", S3Bucket: "b", S3PrivateBucket: "docs", S3PublicBaseURL: "https://media.example.com"}
}

func TestFromConfig_s3(t *testing.T) {
	s, err := FromConfig(s3Config())
	require.NoError(t, err)
	assert.IsType(t, &S3Storage{}, s.Public)
	assert.IsType(t, &PrivateStorage{}, s.Private)
	assert.IsType(t, &s3Mover{}, s.Mover)
}

func TestFromConfig_s3NeedsADifferentPrivateBucket(t *testing.T) {
	cfg := s3Config()
	cfg.S3PrivateBucket = ""
	_, err := FromConfig(cfg)
	assert.Error(t, err)
	cfg.S3PrivateBucket = cfg.S3Bucket
	_, err = FromConfig(cfg)
	assert.Error(t, err, "the public bucket can be read by anyone")
}

func TestFromConfig_unknownDriver(t *testing.T) {
	_, err := FromConfig(config.Config{StorageDriver: "ftp"})
	assert.Error(t, err)
}

// The local driver's public directory is served as cmd/api mounts it
// (r.Static("/api/v1/uploads", MediaUploadDir)); no request path reaches
// the private directory beside it.
func TestFromConfig_localPrivateFilesAreNotServedWithTheUploads(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{StorageDriver: "local", MediaUploadDir: filepath.Join(root, "uploads"), MediaPrivateDir: filepath.Join(root, "uploads-private"), PublicAPIBaseURL: "https://api.example.com"}
	s, err := FromConfig(cfg)
	require.NoError(t, err)
	ref, err := s.Private.Save(context.Background(), tenantA, "x.pdf", bytes.NewReader([]byte("%PDF-secret")))
	require.NoError(t, err)
	key := strings.TrimPrefix(ref, PrivateRefPrefix)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Static("/api/v1/uploads", cfg.MediaUploadDir)

	url, err := s.Public.Save(context.Background(), tenantA, "p.png", bytes.NewReader([]byte("png")))
	require.NoError(t, err)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, strings.TrimPrefix(url, "https://api.example.com"), nil))
	require.Equal(t, http.StatusOK, w.Code, "public files are served")

	for _, path := range []string{
		"/api/v1/uploads/" + key,
		"/api/v1/uploads/../uploads-private/" + key,
		"/api/v1/uploads/%2e%2e/uploads-private/" + key,
		"/api/v1/uploads/..%2fuploads-private/" + key,
		"/api/v1/uploads/%2e%2e%2fuploads-private%2f" + strings.ReplaceAll(key, "/", "%2f"),
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.URL.Path, req.URL.RawPath, req.RequestURI = "", "", path
		req.URL, _ = req.URL.Parse(path)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assert.NotContains(t, w.Body.String(), "secret", path)
		assert.NotEqual(t, http.StatusOK, w.Code, path)
	}
}
