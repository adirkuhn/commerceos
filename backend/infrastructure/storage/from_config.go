package storage

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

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

// FromConfig selects the adapters per cfg.StorageDriver ("local" or
// "s3"): the public store, the private one, and the mover between them.
func FromConfig(cfg config.Config) (Stores, error) {
	switch cfg.StorageDriver {
	case "s3":
		if cfg.S3Endpoint == "" || cfg.S3AccessKeyID == "" || cfg.S3SecretAccessKey == "" || cfg.S3Bucket == "" || cfg.S3PublicBaseURL == "" || cfg.S3PrivateBucket == "" {
			return Stores{}, fmt.Errorf("storage: STORAGE_DRIVER=s3 requires S3_ENDPOINT, S3_ACCESS_KEY_ID, S3_SECRET_ACCESS_KEY, S3_BUCKET, S3_PRIVATE_BUCKET, S3_PUBLIC_BASE_URL")
		}
		if cfg.S3PrivateBucket == cfg.S3Bucket {
			return Stores{}, fmt.Errorf("storage: S3_PRIVATE_BUCKET must not be S3_BUCKET (%q), which anyone may read", cfg.S3Bucket)
		}
		client, err := minio.New(cfg.S3Endpoint, &minio.Options{
			Creds:  credentials.NewStaticV4(cfg.S3AccessKeyID, cfg.S3SecretAccessKey, ""),
			Secure: cfg.S3UseSSL,
		})
		if err != nil {
			return Stores{}, fmt.Errorf("storage: minio client: %w", err)
		}
		public := NewS3Storage(client, cfg.S3Bucket, cfg.S3PublicBaseURL)
		return Stores{
			Public:  public,
			Private: NewPrivateStorage(NewPrivateS3Storage(client, cfg.S3PrivateBucket), public),
			Mover:   &s3Mover{client: client, publicBucket: cfg.S3Bucket, privateBucket: cfg.S3PrivateBucket, publicPrefix: public.prefix},
			Archive: newS3Archive(client, cfg.S3PrivateBucket),
		}, nil
	case "local":
		if err := privateDirOutside(cfg.MediaUploadDir, cfg.MediaPrivateDir); err != nil {
			return Stores{}, err
		}
		public := NewLocalStorage(cfg.MediaUploadDir, cfg.PublicAPIBaseURL+"/api/v1/uploads")
		return Stores{
			Public:  public,
			Private: NewPrivateStorage(NewPrivateLocalStorage(cfg.MediaPrivateDir), public),
			Mover:   &localMover{publicDir: cfg.MediaUploadDir, privateDir: cfg.MediaPrivateDir, publicPrefix: public.prefix},
			Archive: NewPrivateLocalStorage(filepath.Join(cfg.MediaPrivateDir, strings.TrimSuffix(ArchivePrefix, "/"))),
		}, nil
	default:
		return Stores{}, fmt.Errorf("storage: unknown STORAGE_DRIVER %q (want \"local\" or \"s3\")", cfg.StorageDriver)
	}
}

// privateDirOutside refuses a private directory the public one contains
// (or is): /api/v1/uploads serves everything under the public directory.
func privateDirOutside(publicDir, privateDir string) error {
	if privateDir == "" {
		return fmt.Errorf("storage: STORAGE_DRIVER=local requires MEDIA_PRIVATE_DIR")
	}
	pub, err := filepath.Abs(publicDir)
	if err != nil {
		return fmt.Errorf("storage: MEDIA_UPLOAD_DIR: %w", err)
	}
	priv, err := filepath.Abs(privateDir)
	if err != nil {
		return fmt.Errorf("storage: MEDIA_PRIVATE_DIR: %w", err)
	}
	if rel, err := filepath.Rel(pub, priv); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("storage: MEDIA_PRIVATE_DIR (%s) must not be inside MEDIA_UPLOAD_DIR (%s), which is served publicly", privateDir, publicDir)
	}
	return nil
}
