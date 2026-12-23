package deliveries

import (
	"context"
	"io"
)

// FileStorage keeps a file's bytes (the same shape as pms.FileStorage;
// domains don't import each other). What Save returns tells where the file
// is kept; it is read back with Get, never opened as a link.
type FileStorage interface {
	Save(ctx context.Context, tenantID, filename string, data io.Reader) (url string, err error)
	Get(ctx context.Context, url string) (io.ReadCloser, error)
	Delete(ctx context.Context, url string) error
}
