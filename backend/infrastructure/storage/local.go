// Package storage adapts the domain's pms.FileStorage port to a real
// backend. LocalStorage saves to the local filesystem — swapping to S3 or a
// CDN later means adding a new adapter here, never touching domain or
// application code.
package storage

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/adirkuhn/commerceos/internal/idgen"
)

type LocalStorage struct {
	baseDir string
	// prefix comes before tenantID/name in what Save returns: the URL the
	// directory is served at and a slash, or PrivateRefPrefix.
	prefix string
}

// NewLocalStorage stores in a directory served at baseURL.
func NewLocalStorage(baseDir, baseURL string) *LocalStorage {
	return &LocalStorage{baseDir: baseDir, prefix: strings.TrimSuffix(baseURL, "/") + "/"}
}

// NewPrivateLocalStorage stores in a directory nothing serves: Save
// returns a private reference (PrivateRefPrefix + tenantID/name).
func NewPrivateLocalStorage(baseDir string) *LocalStorage {
	return &LocalStorage{baseDir: baseDir, prefix: PrivateRefPrefix}
}

// Save writes data under baseDir/tenantID/<generated-id><ext>, where ext is
// taken from filename. filename is never used to build the path beyond its
// extension — filepath.Base is compared against the original to reject any
// path separators (defense in depth; a bare extension can't itself escape
// baseDir, but this makes that safety explicit rather than incidental).
func (s *LocalStorage) Save(_ context.Context, tenantID, filename string, data io.Reader) (string, error) {
	if filepath.Base(filename) != filename {
		return "", fmt.Errorf("localStorage.Save: invalid filename %q", filename)
	}

	dir := filepath.Join(s.baseDir, tenantID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("localStorage.Save: %w", err)
	}

	name := idgen.NewV4() + filepath.Ext(filename)
	f, err := os.Create(filepath.Join(dir, name)) // #nosec G304 -- dir is baseDir/tenant, name a new id plus the extension of a filename without a separator
	if err != nil {
		return "", fmt.Errorf("localStorage.Save: %w", err)
	}
	defer f.Close()

	if _, err := io.Copy(f, data); err != nil {
		return "", fmt.Errorf("localStorage.Save: %w", err)
	}

	return s.prefix + tenantID + "/" + name, nil
}

// Delete removes the file at url. Deleting a file that's already gone is
// not an error — the end state (file absent) is what the caller wants.
func (s *LocalStorage) Delete(_ context.Context, url string) error {
	path, err := s.path(url)
	if err != nil {
		return fmt.Errorf("localStorage.Delete: %w", err)
	}
	err = os.Remove(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("localStorage.Delete: %w", err)
	}
	return nil
}

// Get re-opens a previously-saved file for reading. The caller owns the
// returned ReadCloser and must Close it.
func (s *LocalStorage) Get(_ context.Context, url string) (io.ReadCloser, error) {
	path, err := s.path(url)
	if err != nil {
		return nil, fmt.Errorf("localStorage.Get: %w", err)
	}
	f, err := os.Open(path) // #nosec G304 -- path() keeps the key inside baseDir (filepath.IsLocal)
	if err != nil {
		return nil, fmt.Errorf("localStorage.Get: %w", err)
	}
	return f, nil
}

// path is where the file url (or reference) names is kept: always inside
// baseDir, which a stored value is never allowed to leave.
func (s *LocalStorage) path(url string) (string, error) {
	rel := strings.TrimPrefix(url, s.prefix)
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%q is outside the storage directory", url)
	}
	return filepath.Join(s.baseDir, rel), nil
}
