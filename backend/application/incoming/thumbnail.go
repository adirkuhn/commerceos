//events:none a thumbnail is a cached render of a file, not a business action; the document and its files are unchanged

package incoming

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ThumbnailMaker draws a small JPEG picture of a file: a PDF's first page
// or an image. It answers incoming.ErrNoThumbnail for a file it cannot
// draw and incoming.ErrThumbnailUnavailable when it cannot draw one now.
type ThumbnailMaker interface {
	Make(ctx context.Context, f File) ([]byte, error)
}

// thumbnails is what makes and keeps documents' thumbnails.
type thumbnails struct {
	repo  incoming.ThumbnailRepository
	maker ThumbnailMaker
}

// WithThumbnails gives documents a small picture of their file, made on
// first request and kept in the file storage.
func (s *Service) WithThumbnails(repo incoming.ThumbnailRepository, maker ThumbnailMaker) *Service {
	s.thumbs = &thumbnails{repo: repo, maker: maker}
	return s
}

// thumbnailName is the name a thumbnail is stored under.
const thumbnailName = "thumbnail.jpg"

// Thumbnail is a small JPEG picture of the document's first PDF or image
// file. It is made the first time it is asked for and kept, one per file
// content; later requests read the kept one.
func (s *Service) Thumbnail(ctx context.Context, id string) (*File, error) {
	var a incoming.Attachment
	var kept string
	var found bool
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		d, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		var ok bool
		if a, ok = incoming.ThumbnailFile(*d); !ok || s.thumbs == nil {
			return incoming.ErrNoThumbnail
		}
		if a.SHA256 != "" {
			kept, found, err = s.thumbs.repo.Thumbnail(ctx, a.SHA256)
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("incomingThumbnail: %w", err)
	}
	if found {
		if data, err := s.readFile(ctx, kept); err == nil {
			return thumbnailFile(data), nil
		}
		// The kept picture is gone from the storage: make it again below.
	}
	data, err := s.readFile(ctx, a.URL)
	if err != nil {
		return nil, fmt.Errorf("incomingThumbnail: %w", err)
	}
	ct := a.ContentType
	if ct == "" {
		ct = Sniff(data)
	}
	if !incoming.Thumbnailed(ct) {
		return nil, fmt.Errorf("incomingThumbnail: %w", incoming.ErrNoThumbnail)
	}
	pic, err := s.thumbs.maker.Make(ctx, File{Name: a.FileName, ContentType: incoming.BaseType(ct), Data: data})
	if err != nil {
		return nil, fmt.Errorf("incomingThumbnail: %w", err)
	}
	if a.SHA256 != "" {
		replacing := ""
		if found {
			replacing = kept
		}
		s.keepThumbnail(ctx, a.SHA256, pic, replacing)
	}
	return thumbnailFile(pic), nil
}

func thumbnailFile(data []byte) *File {
	return &File{Name: thumbnailName, ContentType: "image/jpeg", Data: data}
}

// keepThumbnail stores a made picture for later requests. Failing to keep
// it only means it is made again next time, so errors are logged.
func (s *Service) keepThumbnail(ctx context.Context, sha string, pic []byte, replacing string) {
	url, err := s.files.Save(ctx, tenant.IDFromContext(ctx), thumbnailName, bytes.NewReader(pic))
	if err != nil {
		log.Printf("incoming: keep thumbnail: %v", err)
		return
	}
	var saved bool
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) (err error) {
		saved, err = s.thumbs.repo.SaveThumbnail(ctx, sha, url, replacing)
		return err
	})
	switch {
	case err != nil:
		log.Printf("incoming: keep thumbnail: %v", err)
		s.deleteFile(ctx, url)
	case !saved:
		// Another request kept one first.
		s.deleteFile(ctx, url)
	case replacing != "":
		s.deleteFile(ctx, replacing)
	}
}

// readFile reads a stored file, at most a document file's size.
func (s *Service) readFile(ctx context.Context, url string) ([]byte, error) {
	rc, err := s.files.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(io.LimitReader(rc, incoming.MaxFileBytes+1))
}

// forgetThumbnails removes, in the caller's tenant transaction, the
// thumbnails of the removed files that no document has any more; it
// returns their storage URLs, to delete once the transaction is done.
func (s *Service) forgetThumbnails(ctx context.Context, removed []incoming.Attachment) ([]string, error) {
	if s.thumbs == nil {
		return nil, nil
	}
	var shas []string
	for _, a := range removed {
		if a.SHA256 != "" {
			shas = append(shas, a.SHA256)
		}
	}
	if len(shas) == 0 {
		return nil, nil
	}
	return s.thumbs.repo.ForgetThumbnails(ctx, shas)
}
