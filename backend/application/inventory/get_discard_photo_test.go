package inventory_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinventory "github.com/adirkuhn/commerceos/application/inventory"
	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
)

type stubDiscardPhotos struct {
	ref   string
	err   error
	gotID string
}

func (s *stubDiscardPhotos) DiscardPhoto(_ context.Context, id string) (string, error) {
	s.gotID = id
	return s.ref, s.err
}

type stubPhotoFiles struct {
	data   []byte
	err    error
	gotRef string
}

func (s *stubPhotoFiles) Get(_ context.Context, ref string) (io.ReadCloser, error) {
	s.gotRef = ref
	if s.err != nil {
		return nil, s.err
	}
	return io.NopCloser(bytes.NewReader(s.data)), nil
}

var pngBytes = []byte("\x89PNG\r\n\x1a\n0000")

func TestGetDiscardPhoto_readsTheStoredPhoto(t *testing.T) {
	photos := &stubDiscardPhotos{ref: "private:t/p.png"}
	files := &stubPhotoFiles{data: pngBytes}
	uc := appinventory.NewGetDiscardPhotoUseCase(newMockGormDB(t), photos, files)

	p, err := uc.Execute(context.Background(), "discard-1")

	require.NoError(t, err)
	assert.Equal(t, "discard-1", photos.gotID)
	assert.Equal(t, "private:t/p.png", files.gotRef)
	assert.Equal(t, "image/png", p.ContentType)
	assert.Equal(t, pngBytes, p.Data)
}

func TestGetDiscardPhoto_noPhoto(t *testing.T) {
	uc := appinventory.NewGetDiscardPhotoUseCase(newMockGormDB(t), &stubDiscardPhotos{err: invDomain.ErrDiscardPhotoNotFound}, &stubPhotoFiles{})
	_, err := uc.Execute(context.Background(), "discard-1")
	assert.ErrorIs(t, err, invDomain.ErrDiscardPhotoNotFound)
}

func TestGetDiscardPhoto_anythingButAPictureIsSentAsBytes(t *testing.T) {
	uc := appinventory.NewGetDiscardPhotoUseCase(newMockGormDB(t), &stubDiscardPhotos{ref: "private:t/p.png"}, &stubPhotoFiles{data: []byte("<html><script>")})
	p, err := uc.Execute(context.Background(), "discard-1")
	require.NoError(t, err)
	assert.Equal(t, "application/octet-stream", p.ContentType)
}

func TestGetDiscardPhoto_storageFailure(t *testing.T) {
	uc := appinventory.NewGetDiscardPhotoUseCase(newMockGormDB(t), &stubDiscardPhotos{ref: "private:t/p.png"}, &stubPhotoFiles{err: errors.New("down")})
	_, err := uc.Execute(context.Background(), "discard-1")
	assert.Error(t, err)
}

func TestGetDiscardPhoto_tooLarge(t *testing.T) {
	big := append(append([]byte{}, pngBytes...), make([]byte, appinventory.MaxDiscardPhotoBytes)...)
	uc := appinventory.NewGetDiscardPhotoUseCase(newMockGormDB(t), &stubDiscardPhotos{ref: "private:t/p.png"}, &stubPhotoFiles{data: big})
	_, err := uc.Execute(context.Background(), "discard-1")
	assert.Error(t, err)
}
