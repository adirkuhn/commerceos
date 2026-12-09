package storage

import (
	"context"
	"fmt"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/config"
)

// Store is a configured file store: the pms.FileStorage port plus the
// tenant-wide delete cmd/purgetenant needs.
type Store interface {
	pmsDomain.FileStorage
	DeleteTenant(ctx context.Context, tenantID string) error
}

// FromConfig selects the adapter per cfg.StorageDriver ("local" or "s3").
func FromConfig(cfg config.Config) (Store, error) {
	switch cfg.StorageDriver {
	case "s3":
		if cfg.S3Endpoint == "" || cfg.S3AccessKeyID == "" || cfg.S3SecretAccessKey == "" || cfg.S3Bucket == "" || cfg.S3PublicBaseURL == "" {
			return nil, fmt.Errorf("storage: STORAGE_DRIVER=s3 requires S3_ENDPOINT, S3_ACCESS_KEY_ID, S3_SECRET_ACCESS_KEY, S3_BUCKET, S3_PUBLIC_BASE_URL")
		}
		client, err := minio.New(cfg.S3Endpoint, &minio.Options{
			Creds:  credentials.NewStaticV4(cfg.S3AccessKeyID, cfg.S3SecretAccessKey, ""),
			Secure: cfg.S3UseSSL,
		})
		if err != nil {
			return nil, fmt.Errorf("storage: minio client: %w", err)
		}
		return NewS3Storage(client, cfg.S3Bucket, cfg.S3PublicBaseURL), nil
	case "local":
		return NewLocalStorage(cfg.MediaUploadDir, cfg.PublicAPIBaseURL+"/api/v1/uploads"), nil
	default:
		return nil, fmt.Errorf("storage: unknown STORAGE_DRIVER %q (want \"local\" or \"s3\")", cfg.StorageDriver)
	}
}
