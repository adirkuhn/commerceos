package deliveries

import (
	"context"
	"io"
)

// FileStorage keeps a file's bytes and gives the URL to open it (the same
// shape as pms.FileStorage; domains don't import each other).
type FileStorage interface {
	Save(ctx context.Context, tenantID, filename string, data io.Reader) (url string, err error)
	Delete(ctx context.Context, url string) error
}
