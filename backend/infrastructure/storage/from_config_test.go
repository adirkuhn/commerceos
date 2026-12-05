package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/internal/config"
)

func TestFromConfig_local(t *testing.T) {
	s, err := FromConfig(config.Config{StorageDriver: "local", MediaUploadDir: t.TempDir(), PublicAPIBaseURL: "https://api.example.com"})
	require.NoError(t, err)
	assert.IsType(t, &LocalStorage{}, s)
}

func TestFromConfig_s3NeedsEverySetting(t *testing.T) {
	_, err := FromConfig(config.Config{StorageDriver: "s3", S3Endpoint: "s3.example.com"})
	assert.Error(t, err)
}

func TestFromConfig_s3(t *testing.T) {
	s, err := FromConfig(config.Config{StorageDriver: "s3", S3Endpoint: "s3.example.com", S3AccessKeyID: "k", S3SecretAccessKey: "s", S3Bucket: "b", S3PublicBaseURL: "https://media.example.com"})
	require.NoError(t, err)
	assert.IsType(t, &S3Storage{}, s)
}

func TestFromConfig_unknownDriver(t *testing.T) {
	_, err := FromConfig(config.Config{StorageDriver: "ftp"})
	assert.Error(t, err)
}
