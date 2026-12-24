package inventory

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"gorm.io/gorm"

	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// MaxDiscardPhotoBytes bounds reading a discard photo back.
const MaxDiscardPhotoBytes = 10 << 20

// DiscardPhoto is a discard's photo: its type (sniffed; only the picture
// types a photo may be uploaded as, anything else is plain bytes) and
// bytes.
type DiscardPhoto struct {
	ContentType string
	Data        []byte
}

// photoReader reads a stored file back.
type photoReader interface {
	Get(ctx context.Context, url string) (io.ReadCloser, error)
}

// GetDiscardPhotoUseCase reads a discard's photo back. Photos are kept in
// the private store: the API serves them to the shop's own users only.
type GetDiscardPhotoUseCase struct {
	db     *gorm.DB
	photos invDomain.DiscardPhotoRepository
	files  photoReader
}

func NewGetDiscardPhotoUseCase(db *gorm.DB, photos invDomain.DiscardPhotoRepository, files photoReader) *GetDiscardPhotoUseCase {
	return &GetDiscardPhotoUseCase{db: db, photos: photos, files: files}
}

func (uc *GetDiscardPhotoUseCase) Execute(ctx context.Context, id string) (*DiscardPhoto, error) {
	var ref string
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		ref, err = uc.photos.DiscardPhoto(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getDiscardPhoto: %w", err)
	}
	rc, err := uc.files.Get(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("getDiscardPhoto: %w", err)
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, MaxDiscardPhotoBytes+1))
	if err != nil {
		return nil, fmt.Errorf("getDiscardPhoto: %w", err)
	}
	if len(data) > MaxDiscardPhotoBytes {
		return nil, fmt.Errorf("getDiscardPhoto: stored photo is larger than %d bytes", MaxDiscardPhotoBytes)
	}
	kind := http.DetectContentType(data)
	if !allowedDiscardPhotoContentTypes[kind] {
		kind = "application/octet-stream"
	}
	return &DiscardPhoto{ContentType: kind, Data: data}, nil
}
