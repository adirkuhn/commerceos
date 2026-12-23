package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/minio/minio-go/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubS3Copier struct {
	stubS3Client
	src     minio.CopySrcOptions
	dst     minio.CopyDestOptions
	copyErr error
}

func (s *stubS3Copier) CopyObject(_ context.Context, dst minio.CopyDestOptions, src minio.CopySrcOptions) (minio.UploadInfo, error) {
	s.src, s.dst = src, dst
	return minio.UploadInfo{}, s.copyErr
}

func TestS3Mover_CopyToPrivate_copiesTheSameKeyServerSide(t *testing.T) {
	client := &stubS3Copier{}
	m := &s3Mover{client: client, publicBucket: "product-media", privateBucket: "commerceos-documents", publicPrefix: "https://media.example.com/"}

	ref, err := m.CopyToPrivate(context.Background(), tenantA, "https://media.example.com/"+tenantA+"/x.pdf")

	require.NoError(t, err)
	assert.Equal(t, PrivateRefPrefix+tenantA+"/x.pdf", ref)
	assert.Equal(t, "product-media", client.src.Bucket)
	assert.Equal(t, tenantA+"/x.pdf", client.src.Object)
	assert.Equal(t, "commerceos-documents", client.dst.Bucket)
	assert.Equal(t, tenantA+"/x.pdf", client.dst.Object)
	assert.False(t, client.removeCalled, "copying never deletes the public copy")
	planned, err := m.PrivateRef(tenantA, "https://media.example.com/"+tenantA+"/x.pdf")
	require.NoError(t, err)
	assert.Equal(t, ref, planned)
}

func TestS3Mover_CopyToPrivate_refusesWhatIsNotThatTenantsPublicFile(t *testing.T) {
	m := &s3Mover{client: &stubS3Copier{}, publicBucket: "p", privateBucket: "d", publicPrefix: "https://media.example.com/"}
	for _, url := range []string{
		"https://elsewhere.example.com/" + tenantA + "/x.pdf",
		"https://media.example.com/" + tenantB + "/x.pdf",
		"https://media.example.com/" + tenantA + "/../" + tenantB + "/x.pdf",
		"https://media.example.com/" + tenantA + "/sub/x.pdf",
		PrivateRefPrefix + tenantA + "/x.pdf",
	} {
		_, err := m.CopyToPrivate(context.Background(), tenantA, url)
		assert.ErrorIs(t, err, ErrNotMovable, url)
	}
}

func TestS3Mover_CopyToPrivate_wrapsCopyErrors(t *testing.T) {
	m := &s3Mover{client: &stubS3Copier{copyErr: errors.New("boom")}, publicBucket: "p", privateBucket: "d", publicPrefix: "https://media.example.com/"}
	_, err := m.CopyToPrivate(context.Background(), tenantA, "https://media.example.com/"+tenantA+"/x.pdf")
	assert.Error(t, err)
	assert.NotErrorIs(t, err, ErrNotMovable)
}

func TestS3Mover_DeletePublic_removesThePublicKeyOfAPrivateReference(t *testing.T) {
	client := &stubS3Copier{}
	m := &s3Mover{client: client, publicBucket: "product-media", privateBucket: "commerceos-documents", publicPrefix: "https://media.example.com/"}

	require.NoError(t, m.DeletePublic(context.Background(), PrivateRefPrefix+tenantA+"/x.pdf"))
	assert.Equal(t, "product-media", client.removeBucket)
	assert.Equal(t, tenantA+"/x.pdf", client.removeKey)
	assert.Equal(t, "https://media.example.com/"+tenantA+"/x.pdf", m.PublicURL(PrivateRefPrefix+tenantA+"/x.pdf"))

	assert.ErrorIs(t, m.DeletePublic(context.Background(), "https://media.example.com/"+tenantA+"/x.pdf"), ErrNotMovable)
}

func TestLocalMover_copiesThenDeletesThePublicFile(t *testing.T) {
	root := t.TempDir()
	public, private := filepath.Join(root, "uploads"), filepath.Join(root, "uploads-private")
	require.NoError(t, os.MkdirAll(filepath.Join(public, tenantA), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(public, tenantA, "x.pdf"), []byte("%PDF"), 0o644))
	m := &localMover{publicDir: public, privateDir: private, publicPrefix: "https://api.example.com/api/v1/uploads/"}

	ref, err := m.CopyToPrivate(context.Background(), tenantA, "https://api.example.com/api/v1/uploads/"+tenantA+"/x.pdf")
	require.NoError(t, err)
	assert.Equal(t, PrivateRefPrefix+tenantA+"/x.pdf", ref)
	data, err := os.ReadFile(filepath.Join(private, tenantA, "x.pdf"))
	require.NoError(t, err)
	assert.Equal(t, "%PDF", string(data))
	_, err = os.Stat(filepath.Join(public, tenantA, "x.pdf"))
	require.NoError(t, err, "still there until DeletePublic")

	require.NoError(t, m.DeletePublic(context.Background(), ref))
	_, err = os.Stat(filepath.Join(public, tenantA, "x.pdf"))
	assert.True(t, os.IsNotExist(err))
	assert.NoError(t, m.DeletePublic(context.Background(), ref), "already gone is fine")

	_, err = m.CopyToPrivate(context.Background(), tenantA, "https://api.example.com/api/v1/uploads/"+tenantB+"/x.pdf")
	assert.ErrorIs(t, err, ErrNotMovable)
}
