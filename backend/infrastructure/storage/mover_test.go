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

func TestS3Mover_ArchivePublic_movesThePublicCopyUnderOldPublicInThePrivateBucket(t *testing.T) {
	client := &stubS3Copier{}
	m := &s3Mover{client: client, publicBucket: "product-media", privateBucket: "commerceos-documents", publicPrefix: "https://media.example.com/"}

	require.NoError(t, m.ArchivePublic(context.Background(), PrivateRefPrefix+tenantA+"/x.pdf"))
	assert.Equal(t, "product-media", client.src.Bucket)
	assert.Equal(t, tenantA+"/x.pdf", client.src.Object)
	assert.Equal(t, "commerceos-documents", client.dst.Bucket)
	assert.Equal(t, ArchivePrefix+tenantA+"/x.pdf", client.dst.Object)
	assert.True(t, client.removeCalled, "the public copy goes once archived")
	assert.Equal(t, "product-media", client.removeBucket)
	assert.Equal(t, tenantA+"/x.pdf", client.removeKey)
	assert.Equal(t, "https://media.example.com/"+tenantA+"/x.pdf", m.PublicURL(PrivateRefPrefix+tenantA+"/x.pdf"))

	assert.ErrorIs(t, m.ArchivePublic(context.Background(), "https://media.example.com/"+tenantA+"/x.pdf"), ErrNotMovable)
}

func TestS3Mover_ArchivePublic_keepsThePublicCopyWhenTheArchiveCopyFails(t *testing.T) {
	client := &stubS3Copier{copyErr: errors.New("boom")}
	m := &s3Mover{client: client, publicBucket: "product-media", privateBucket: "commerceos-documents", publicPrefix: "https://media.example.com/"}

	assert.Error(t, m.ArchivePublic(context.Background(), PrivateRefPrefix+tenantA+"/x.pdf"))
	assert.False(t, client.removeCalled, "never removed without an archive copy")
}

func TestS3Mover_ArchivePublic_aPublicCopyAlreadyGoneIsDone(t *testing.T) {
	client := &stubS3Copier{copyErr: minio.ErrorResponse{Code: "NoSuchKey", StatusCode: 404}}
	m := &s3Mover{client: client, publicBucket: "product-media", privateBucket: "commerceos-documents", publicPrefix: "https://media.example.com/"}

	assert.NoError(t, m.ArchivePublic(context.Background(), PrivateRefPrefix+tenantA+"/x.pdf"))
	assert.False(t, client.removeCalled)
}

func TestLocalMover_copiesThenArchivesThePublicFile(t *testing.T) {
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
	require.NoError(t, err, "still there until ArchivePublic")

	require.NoError(t, m.ArchivePublic(context.Background(), ref))
	_, err = os.Stat(filepath.Join(public, tenantA, "x.pdf"))
	assert.True(t, os.IsNotExist(err), "gone from the public folder")
	data, err = os.ReadFile(filepath.Join(private, ArchivePrefix+tenantA, "x.pdf"))
	require.NoError(t, err, "kept under old-public/ in the private folder")
	assert.Equal(t, "%PDF", string(data))
	assert.NoError(t, m.ArchivePublic(context.Background(), ref), "already archived is fine")

	_, err = m.CopyToPrivate(context.Background(), tenantA, "https://api.example.com/api/v1/uploads/"+tenantB+"/x.pdf")
	assert.ErrorIs(t, err, ErrNotMovable)
}
