package storage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
)

// validTenantID guards DeleteTenant: the tenant id becomes a directory name
// or key prefix, so anything but a canonical UUID is refused outright.
func validTenantID(tenantID string) error {
	parsed, err := uuid.Parse(tenantID)
	if err != nil || parsed.String() != tenantID {
		return fmt.Errorf("storage.DeleteTenant: %q is not a tenant id", tenantID)
	}
	return nil
}

// DeleteTenant removes every file saved for tenantID (Save writes them all
// under baseDir/tenantID). Used only by cmd/purgetenant for test shops.
func (s *LocalStorage) DeleteTenant(_ context.Context, tenantID string) error {
	if err := validTenantID(tenantID); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(s.baseDir, tenantID)); err != nil {
		return fmt.Errorf("localStorage.DeleteTenant: %w", err)
	}
	return nil
}

// s3Lister is the listing slice of *minio.Client DeleteTenant needs.
type s3Lister interface {
	ListObjects(ctx context.Context, bucketName string, opts minio.ListObjectsOptions) <-chan minio.ObjectInfo
}

// DeleteTenant removes every object under the tenantID/ prefix (below
// keyRoot).
func (s *S3Storage) DeleteTenant(ctx context.Context, tenantID string) error {
	if err := validTenantID(tenantID); err != nil {
		return err
	}
	lister, ok := s.client.(s3Lister)
	if !ok {
		return fmt.Errorf("s3Storage.DeleteTenant: client cannot list objects")
	}
	for obj := range lister.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: s.keyRoot + tenantID + "/", Recursive: true}) {
		if obj.Err != nil {
			return fmt.Errorf("s3Storage.DeleteTenant: list: %w", obj.Err)
		}
		if err := s.client.RemoveObject(ctx, s.bucket, obj.Key, minio.RemoveObjectOptions{}); err != nil {
			return fmt.Errorf("s3Storage.DeleteTenant: remove: %w", err)
		}
	}
	return nil
}
