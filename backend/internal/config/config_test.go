package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestLoad_bankConnectionsAreOffByDefault(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("BANK_CONNECTIONS_ENABLED", "")
	t.Setenv("ENABLEBANKING_APP_ID", "")
	t.Setenv("ENABLEBANKING_KEY_FILE", "")
	cfg := Load()
	assert.False(t, cfg.BankConnectionsEnabled)
	assert.Empty(t, cfg.EnableBankingKeyPEM)

	t.Setenv("BANK_CONNECTIONS_ENABLED", "yes")
	assert.False(t, Load().BankConnectionsEnabled, "only \"true\" switches them on")
}

func TestLoad_bankConnectionsReadTheKeyFile(t *testing.T) {
	setRequiredEnv(t)
	key := filepath.Join(t.TempDir(), "eb.pem")
	require.NoError(t, os.WriteFile(key, []byte("-----BEGIN PRIVATE KEY-----\n"), 0o600))
	t.Setenv("BANK_CONNECTIONS_ENABLED", "true")
	t.Setenv("ENABLEBANKING_APP_ID", "app-1")
	t.Setenv("ENABLEBANKING_KEY_FILE", key)

	cfg := Load()
	assert.True(t, cfg.BankConnectionsEnabled)
	assert.Equal(t, "app-1", cfg.EnableBankingAppID)
	assert.Equal(t, "-----BEGIN PRIVATE KEY-----\n", cfg.EnableBankingKeyPEM)

	t.Setenv("ENABLEBANKING_KEY_FILE", filepath.Join(t.TempDir(), "missing.pem"))
	assert.Empty(t, Load().EnableBankingKeyPEM)
}
