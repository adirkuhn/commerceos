package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/minio/minio-go/v7"
)

// ErrNotMovable: the value is not a public file of the tenant this store
// saved (another host's URL, another tenant's key, already private).
var ErrNotMovable = errors.New("not a public file of this tenant")

// PrivateMover moves a file saved publicly into the private store. The
// copy keeps the object's key, so a private reference tells where its
// public copy was.
type PrivateMover interface {
	// CopyToPrivate copies the public file at url, saved for tenantID,
	// into the private store, and returns its private reference. The
	// public copy stays.
	CopyToPrivate(ctx context.Context, tenantID, url string) (string, error)
	// DeletePublic deletes the public copy of the private file ref.
	// Already gone is not an error.
	DeletePublic(ctx context.Context, ref string) error
	// PublicURL is the URL the public copy of ref has (or had).
	PublicURL(ref string) string
}

// movableKey is the key url names, when it is one of tenantID's files the
// public store saved (tenantID/<name>, one level, nothing climbing out).
func movableKey(publicPrefix, tenantID, url string) (string, error) {
	if !strings.HasPrefix(url, publicPrefix) {
		return "", ErrNotMovable
	}
	key := strings.TrimPrefix(url, publicPrefix)
	name, ok := strings.CutPrefix(key, tenantID+"/")
	if tenantID == "" || !ok || name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return "", ErrNotMovable
	}
	return key, nil
}

func privateKey(ref string) (string, error) {
	key, ok := strings.CutPrefix(ref, PrivateRefPrefix)
	if !ok || !filepath.IsLocal(key) {
		return "", ErrNotMovable
	}
	return key, nil
}

// s3Copier is the slice of *minio.Client moving needs.
type s3Copier interface {
	CopyObject(ctx context.Context, dst minio.CopyDestOptions, src minio.CopySrcOptions) (minio.UploadInfo, error)
	RemoveObject(ctx context.Context, bucketName, objectName string, opts minio.RemoveObjectOptions) error
}

type s3Mover struct {
	client                      s3Copier
	publicBucket, privateBucket string
	publicPrefix                string
}

// CopyToPrivate copies on the server: the bytes never pass through here.
func (m *s3Mover) CopyToPrivate(ctx context.Context, tenantID, url string) (string, error) {
	key, err := movableKey(m.publicPrefix, tenantID, url)
	if err != nil {
		return "", err
	}
	if _, err := m.client.CopyObject(ctx,
		minio.CopyDestOptions{Bucket: m.privateBucket, Object: key},
		minio.CopySrcOptions{Bucket: m.publicBucket, Object: key}); err != nil {
		return "", fmt.Errorf("s3Mover.CopyToPrivate: %w", err)
	}
	return PrivateRefPrefix + key, nil
}

func (m *s3Mover) DeletePublic(ctx context.Context, ref string) error {
	key, err := privateKey(ref)
	if err != nil {
		return err
	}
	if err := m.client.RemoveObject(ctx, m.publicBucket, key, minio.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("s3Mover.DeletePublic: %w", err)
	}
	return nil
}

func (m *s3Mover) PublicURL(ref string) string {
	return m.publicPrefix + strings.TrimPrefix(ref, PrivateRefPrefix)
}

type localMover struct {
	publicDir, privateDir string
	publicPrefix          string
}

func (m *localMover) CopyToPrivate(_ context.Context, tenantID, url string) (string, error) {
	key, err := movableKey(m.publicPrefix, tenantID, url)
	if err != nil {
		return "", err
	}
	if err := copyFile(filepath.Join(m.publicDir, key), filepath.Join(m.privateDir, key)); err != nil {
		return "", fmt.Errorf("localMover.CopyToPrivate: %w", err)
	}
	return PrivateRefPrefix + key, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func (m *localMover) DeletePublic(_ context.Context, ref string) error {
	key, err := privateKey(ref)
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(m.publicDir, key)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("localMover.DeletePublic: %w", err)
	}
	return nil
}

func (m *localMover) PublicURL(ref string) string {
	return m.publicPrefix + strings.TrimPrefix(ref, PrivateRefPrefix)
}
