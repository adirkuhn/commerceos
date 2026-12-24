package storage

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/minio/minio-go/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	tenantA = "11111111-1111-4111-8111-111111111111"
	tenantB = "22222222-2222-4222-8222-222222222222"
)

func TestLocalStorage_DeleteTenant_removesOnlyThatTenantsFiles(t *testing.T) {
	dir := t.TempDir()
	s := NewLocalStorage(dir, "https://api.example.com/uploads")
	_, err := s.Save(context.Background(), tenantA, "a.pdf", bytes.NewReader([]byte("a")))
	require.NoError(t, err)
	_, err = s.Save(context.Background(), tenantB, "b.pdf", bytes.NewReader([]byte("b")))
	require.NoError(t, err)

	require.NoError(t, s.DeleteTenant(context.Background(), tenantA))

	_, err = os.Stat(filepath.Join(dir, tenantA))
	assert.True(t, os.IsNotExist(err))
	entries, err := os.ReadDir(filepath.Join(dir, tenantB))
	require.NoError(t, err)
	assert.Len(t, entries, 1)
}

func TestLocalStorage_DeleteTenant_noFilesIsFine(t *testing.T) {
	s := NewLocalStorage(t.TempDir(), "https://api.example.com/uploads")
	assert.NoError(t, s.DeleteTenant(context.Background(), tenantA))
}

func TestLocalStorage_DeleteTenant_refusesAnythingButATenantID(t *testing.T) {
	dir := t.TempDir()
	s := NewLocalStorage(filepath.Join(dir, "uploads"), "https://api.example.com/uploads")
	for _, bad := range []string{"", "..", "../uploads", "not-a-uuid", tenantA + "/.."} {
		assert.Error(t, s.DeleteTenant(context.Background(), bad), bad)
	}
}

type stubS3Lister struct {
	stubS3Client
	listed  string
	objects []string
	removed []string
}

func (s *stubS3Lister) ListObjects(_ context.Context, _ string, opts minio.ListObjectsOptions) <-chan minio.ObjectInfo {
	s.listed = opts.Prefix
	ch := make(chan minio.ObjectInfo, len(s.objects))
	for _, key := range s.objects {
		ch <- minio.ObjectInfo{Key: key}
	}
	close(ch)
	return ch
}

func (s *stubS3Lister) RemoveObject(_ context.Context, _ string, objectName string, _ minio.RemoveObjectOptions) error {
	s.removed = append(s.removed, objectName)
	return nil
}

func (s *stubS3Lister) PutObject(context.Context, string, string, io.Reader, int64, minio.PutObjectOptions) (minio.UploadInfo, error) {
	return minio.UploadInfo{}, nil
}

func TestS3Storage_DeleteTenant_removesEveryObjectUnderTheTenantPrefix(t *testing.T) {
	client := &stubS3Lister{objects: []string{tenantA + "/x.pdf", tenantA + "/y.png"}}
	s := newS3Storage(client, "media", "https://media.example.com")

	require.NoError(t, s.DeleteTenant(context.Background(), tenantA))

	assert.Equal(t, tenantA+"/", client.listed)
	assert.Equal(t, []string{tenantA + "/x.pdf", tenantA + "/y.png"}, client.removed)
}

func TestS3Archive_DeleteTenant_removesTheTenantsArchivedCopies(t *testing.T) {
	client := &stubS3Lister{objects: []string{"old-public/" + tenantA + "/x.pdf"}}
	a := newS3Archive(client, "documents")

	require.NoError(t, a.DeleteTenant(context.Background(), tenantA))

	assert.Equal(t, "old-public/"+tenantA+"/", client.listed)
	assert.Equal(t, []string{"old-public/" + tenantA + "/x.pdf"}, client.removed)
	assert.Error(t, a.DeleteTenant(context.Background(), "../x"))
}

func TestS3Storage_DeleteTenant_refusesAnythingButATenantID(t *testing.T) {
	s := newS3Storage(&stubS3Lister{}, "media", "https://media.example.com")
	assert.Error(t, s.DeleteTenant(context.Background(), ""))
}
