package repositories

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var _ incoming.ThumbnailRepository = (*IncomingDocumentRepo)(nil)

// Thumbnail implements incoming.ThumbnailRepository.
func (r *IncomingDocumentRepo) Thumbnail(ctx context.Context, sha256 string) (string, bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", false, err
	}
	var urls []string
	if err := tx.Raw(`SELECT url FROM incoming_file_thumbnails WHERE tenant_id = ? AND sha256 = ?`,
		tenant.IDFromContext(ctx), sha256).Scan(&urls).Error; err != nil {
		return "", false, fmt.Errorf("incomingDocumentRepo.Thumbnail: %w", err)
	}
	if len(urls) == 0 {
		return "", false, nil
	}
	return urls[0], true, nil
}

// SaveThumbnail implements incoming.ThumbnailRepository.
func (r *IncomingDocumentRepo) SaveThumbnail(ctx context.Context, sha256, url, replacing string) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	tid := tenant.IDFromContext(ctx)
	res := tx.Exec(`INSERT INTO incoming_file_thumbnails (tenant_id, sha256, url) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, tid, sha256, url)
	if replacing != "" {
		res = tx.Exec(`UPDATE incoming_file_thumbnails SET url = ?, created_at = NOW() WHERE tenant_id = ? AND sha256 = ? AND url = ?`,
			url, tid, sha256, replacing)
	}
	if res.Error != nil {
		return false, fmt.Errorf("incomingDocumentRepo.SaveThumbnail: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}

// ForgetThumbnails implements incoming.ThumbnailRepository. A file is
// still in use while one of the shop's documents has a file of its content.
// (Only a document's own files are removed through it: a purchase order's
// receiving file is kept there, and so is its thumbnail.)
func (r *IncomingDocumentRepo) ForgetThumbnails(ctx context.Context, sha256s []string) ([]string, error) {
	if len(sha256s) == 0 {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var urls []string
	if err := tx.Raw(`DELETE FROM incoming_file_thumbnails t
		WHERE t.tenant_id = ? AND t.sha256 IN ?
		  AND NOT EXISTS (SELECT 1 FROM incoming_document_attachments a WHERE a.tenant_id = t.tenant_id AND a.sha256 = t.sha256)
		RETURNING t.url`, tenant.IDFromContext(ctx), sha256s).Scan(&urls).Error; err != nil {
		return nil, fmt.Errorf("incomingDocumentRepo.ForgetThumbnails: %w", err)
	}
	return urls, nil
}
