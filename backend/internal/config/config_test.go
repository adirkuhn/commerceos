package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func setRequiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DB_DSN", "dsn")
	t.Setenv("NATS_URL", "nats://localhost:4222")
	t.Setenv("JWT_SECRET", "secret")
	t.Setenv("INTEGRATIONS_ENCRYPTION_SECRET", "enc-secret")
	t.Setenv("API_PUBLIC_BASE_URL", "https://api.example.com")
	t.Setenv("FRONTEND_BASE_URL", "https://app.example.com")
}

func TestLoad_defaultsStorageDriverToLocal(t *testing.T) {
	setRequiredEnv(t)

	cfg := Load()

	assert.Equal(t, "local", cfg.StorageDriver)
	assert.Equal(t, "./uploads", cfg.MediaUploadDir)
	assert.False(t, cfg.S3UseSSL)
	assert.Empty(t, cfg.S3Endpoint)
	assert.Empty(t, cfg.S3AccessKeyID)
	assert.Empty(t, cfg.S3SecretAccessKey)
	assert.Empty(t, cfg.S3Bucket)
	assert.Empty(t, cfg.S3PublicBaseURL)
}

func TestLoad_readsS3ConfigWhenStorageDriverIsS3(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("STORAGE_DRIVER", "s3")
	t.Setenv("S3_ENDPOINT", "minio:9000")
	t.Setenv("S3_ACCESS_KEY_ID", "minioadmin")
	t.Setenv("S3_SECRET_ACCESS_KEY", "minioadmin")
	t.Setenv("S3_BUCKET", "product-media")
	t.Setenv("S3_USE_SSL", "true")
	t.Setenv("S3_PUBLIC_BASE_URL", "https://media.example.com")

	cfg := Load()

	assert.Equal(t, "s3", cfg.StorageDriver)
	assert.Equal(t, "minio:9000", cfg.S3Endpoint)
	assert.Equal(t, "minioadmin", cfg.S3AccessKeyID)
	assert.Equal(t, "minioadmin", cfg.S3SecretAccessKey)
	assert.Equal(t, "product-media", cfg.S3Bucket)
	assert.True(t, cfg.S3UseSSL)
	assert.Equal(t, "https://media.example.com", cfg.S3PublicBaseURL)
}

func TestLoad_s3UseSSLDefaultsFalseForAnyNonTrueValue(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("S3_USE_SSL", "yes")

	cfg := Load()

	assert.False(t, cfg.S3UseSSL)
}

func TestLoad_ocrURLIsOptional(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("OCR_URL", "")
	assert.Empty(t, Load().OCRURL, "without it documents are read from e-invoices and PDF text only")

	t.Setenv("OCR_URL", "http://ocrd:8090")
	assert.Equal(t, "http://ocrd:8090", Load().OCRURL)
}

func TestLoad_privateFilesHaveTheirOwnBucketAndDirectory(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("MEDIA_UPLOAD_DIR", "/data/uploads")

	cfg := Load()

	assert.Equal(t, "commerceos-documents", cfg.S3PrivateBucket)
	assert.Equal(t, "/data/uploads-private", cfg.MediaPrivateDir, "beside the public directory, never inside the one /api/v1/uploads serves")

	t.Setenv("S3_PRIVATE_BUCKET", "shop-documents")
	t.Setenv("MEDIA_PRIVATE_DIR", "/data/documents")
	cfg = Load()
	assert.Equal(t, "shop-documents", cfg.S3PrivateBucket)
	assert.Equal(t, "/data/documents", cfg.MediaPrivateDir)
}

// The client IP behind Traefik comes from X-Forwarded-For, trusted only from
// a proxy: by default the private and loopback ranges Docker networks use.
func TestLoad_trustedProxiesDefaultToPrivateAndLoopbackRanges(t *testing.T) {
	setRequiredEnv(t)

	cfg := Load()

	assert.Equal(t, []string{"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"}, cfg.TrustedProxies)
}

func TestLoad_trustedProxiesAreReadFromTheEnvironment(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("TRUSTED_PROXIES", " 172.18.0.0/16 , 10.1.2.3 ")

	cfg := Load()

	assert.Equal(t, []string{"172.18.0.0/16", "10.1.2.3"}, cfg.TrustedProxies)
}

// "none": no proxy in front, the TCP peer is the client.
func TestLoad_trustedProxiesNoneTrustsNoProxy(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("TRUSTED_PROXIES", "none")

	cfg := Load()

	assert.Empty(t, cfg.TrustedProxies)
}
