package incoming

import (
	"context"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	// ErrNoThumbnail: the document has no file a picture can be made of
	// (no file, only an XML e-invoice, or a file that cannot be drawn).
	ErrNoThumbnail = errs.New("INCOMING_NO_THUMBNAIL", "the document has no file to show a small picture of")
	// ErrThumbnailUnavailable: the picture of a PDF cannot be made now
	// because the OCR service that draws PDF pages does not answer.
	ErrThumbnailUnavailable = errs.New("INCOMING_THUMBNAIL_UNAVAILABLE", "the picture of this document cannot be made right now")
)

// Thumbnailed tells whether a file of this content type can have a
// thumbnail: a PDF (its first page) or an image.
func Thumbnailed(contentType string) bool {
	switch BaseType(contentType) {
	case "application/pdf", "image/png", "image/jpeg":
		return true
	}
	return false
}

// ThumbnailFile is the file of a document its thumbnail shows: the first
// PDF or image, in the document's order. ok is false when there is none.
// A file whose type was not recorded (an older purchase order's) is taken
// too; what it is shows once its bytes are read.
func ThumbnailFile(d Document) (Attachment, bool) {
	for _, a := range d.Attachments {
		if a.ContentType == "" || Thumbnailed(a.ContentType) {
			return a, true
		}
	}
	return Attachment{}, false
}

// ThumbnailRepository keeps the thumbnails made of documents' files, one
// per file content (its SHA-256) of a shop. A thumbnail is a render of the
// file, kept so it is made once: the same bytes always give the same
// picture, so it never goes stale, and it is forgotten once no document
// has the file any more. Every call runs in the caller's tenant
// transaction.
type ThumbnailRepository interface {
	// Thumbnail is where the thumbnail of the file is stored; found is
	// false when none was made yet.
	Thumbnail(ctx context.Context, sha256 string) (url string, found bool, err error)
	// SaveThumbnail records url as the file's thumbnail. With replacing
	// empty it adds one; otherwise it takes the place of the one at
	// replacing. saved is false when another request saved one first: the
	// caller then drops its own file.
	SaveThumbnail(ctx context.Context, sha256, url, replacing string) (saved bool, err error)
	// ForgetThumbnails removes the thumbnails of those files that no
	// document of the shop has any more, and returns where they were
	// stored so the caller deletes them.
	ForgetThumbnails(ctx context.Context, sha256s []string) (urls []string, err error)
}
