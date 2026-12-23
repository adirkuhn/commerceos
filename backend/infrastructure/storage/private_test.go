package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPrivateS3Storage_Save_returnsAPrivateReferenceNotAURL(t *testing.T) {
	client := &stubS3Client{}
	s := newPrivateS3Storage(client, "commerceos-documents")

	ref, err := s.Save(context.Background(), tenantA, "invoice.pdf", bytes.NewReader([]byte("%PDF")))

	require.NoError(t, err)
	assert.Equal(t, "commerceos-documents", client.putBucket)
	assert.Equal(t, PrivateRefPrefix+client.putObjectKey, ref)
	assert.True(t, strings.HasPrefix(client.putObjectKey, tenantA+"/"))
	assert.NotContains(t, ref, "http")
}

func TestPrivateS3Storage_GetAndDelete_readTheKeyOfTheReference(t *testing.T) {
	client := &stubS3Client{}
	s := newPrivateS3Storage(client, "commerceos-documents")

	_, err := s.Get(context.Background(), PrivateRefPrefix+tenantA+"/x.pdf")
	require.NoError(t, err)
	assert.Equal(t, "commerceos-documents", client.getBucket)
	assert.Equal(t, tenantA+"/x.pdf", client.getKey)

	require.NoError(t, s.Delete(context.Background(), PrivateRefPrefix+tenantA+"/x.pdf"))
	assert.Equal(t, "commerceos-documents", client.removeBucket)
	assert.Equal(t, tenantA+"/x.pdf", client.removeKey)
}

func TestPrivateLocalStorage_SaveGetDelete(t *testing.T) {
	dir := t.TempDir()
	s := NewPrivateLocalStorage(dir)
	ctx := context.Background()

	ref, err := s.Save(ctx, tenantA, "receipt.jpg", strings.NewReader("jpeg"))
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(ref, PrivateRefPrefix+tenantA+"/"), ref)
	assert.True(t, strings.HasSuffix(ref, ".jpg"))

	rc, err := s.Get(ctx, ref)
	require.NoError(t, err)
	data, _ := io.ReadAll(rc)
	_ = rc.Close()
	assert.Equal(t, "jpeg", string(data))

	require.NoError(t, s.Delete(ctx, ref))
	_, err = os.Stat(filepath.Join(dir, strings.TrimPrefix(ref, PrivateRefPrefix)))
	assert.True(t, os.IsNotExist(err))
}

func TestPrivateLocalStorage_refusesAReferenceOutsideItsDirectory(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "secret.txt"), []byte("x"), 0o600))
	s := NewPrivateLocalStorage(filepath.Join(root, "private"))

	for _, ref := range []string{PrivateRefPrefix + "../secret.txt", PrivateRefPrefix + "/etc/passwd", PrivateRefPrefix + tenantA + "/../../secret.txt"} {
		_, err := s.Get(context.Background(), ref)
		assert.Error(t, err, ref)
		assert.Error(t, s.Delete(context.Background(), ref), ref)
	}
	_, err := os.Stat(filepath.Join(root, "secret.txt"))
	assert.NoError(t, err, "a refused delete leaves the file alone")
}

// recordingStore is a Store that remembers what it was asked for.
type recordingStore struct {
	got, deleted, tenants []string
	saved                 string
	err                   error
}

func (s *recordingStore) Save(context.Context, string, string, io.Reader) (string, error) {
	return s.saved, s.err
}
func (s *recordingStore) Get(_ context.Context, url string) (io.ReadCloser, error) {
	s.got = append(s.got, url)
	return io.NopCloser(strings.NewReader(url)), s.err
}
func (s *recordingStore) Delete(_ context.Context, url string) error {
	s.deleted = append(s.deleted, url)
	return s.err
}
func (s *recordingStore) DeleteTenant(_ context.Context, tenantID string) error {
	s.tenants = append(s.tenants, tenantID)
	return s.err
}

func TestPrivateStorage_savesPrivatelyAndStillReadsFilesSavedBeforeTheMove(t *testing.T) {
	own := &recordingStore{saved: PrivateRefPrefix + tenantA + "/new.pdf"}
	public := &recordingStore{}
	s := NewPrivateStorage(own, public)
	ctx := context.Background()

	ref, err := s.Save(ctx, tenantA, "new.pdf", strings.NewReader("x"))
	require.NoError(t, err)
	assert.Equal(t, PrivateRefPrefix+tenantA+"/new.pdf", ref)

	_, err = s.Get(ctx, ref)
	require.NoError(t, err)
	_, err = s.Get(ctx, "https://media.example.com/"+tenantA+"/old.pdf")
	require.NoError(t, err)
	assert.Equal(t, []string{ref}, own.got)
	assert.Equal(t, []string{"https://media.example.com/" + tenantA + "/old.pdf"}, public.got)

	require.NoError(t, s.Delete(ctx, ref))
	require.NoError(t, s.Delete(ctx, "https://media.example.com/"+tenantA+"/old.pdf"))
	assert.Equal(t, []string{ref}, own.deleted)
	assert.Equal(t, []string{"https://media.example.com/" + tenantA + "/old.pdf"}, public.deleted)
}

func TestStores_DeleteTenant_coversBothStoresAndTheArchive(t *testing.T) {
	public, private, archive := &recordingStore{}, &recordingStore{}, &recordingStore{}
	require.NoError(t, Stores{Public: public, Private: private, Archive: archive}.DeleteTenant(context.Background(), tenantA))
	assert.Equal(t, []string{tenantA}, public.tenants)
	assert.Equal(t, []string{tenantA}, private.tenants)
	assert.Equal(t, []string{tenantA}, archive.tenants, "public copies archived by move-private-files go too")

	failing := &recordingStore{err: errors.New("down")}
	assert.Error(t, Stores{Public: public, Private: failing, Archive: archive}.DeleteTenant(context.Background(), tenantA))
	assert.Error(t, Stores{Public: public, Private: private, Archive: failing}.DeleteTenant(context.Background(), tenantA))
}

func TestPrivateStorage_DeleteTenant_isTheOwnStoresOnly(t *testing.T) {
	own, public := &recordingStore{}, &recordingStore{}
	require.NoError(t, NewPrivateStorage(own, public).DeleteTenant(context.Background(), tenantA))
	assert.Equal(t, []string{tenantA}, own.tenants)
	assert.Empty(t, public.tenants, "Stores.DeleteTenant clears the public store itself")
}
