package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/domain/storedfiles"
)

// PrivateRefPrefix starts every reference the private store returns. A
// reference names a file only the app can read (served by authenticated
// routes); it is never a URL.
const PrivateRefPrefix = storedfiles.PrivatePrefix

// IsPrivateRef reports whether ref is the private store's.
func IsPrivateRef(ref string) bool { return strings.HasPrefix(ref, PrivateRefPrefix) }

// PrivateStorage keeps business documents (purchase invoices, receipts,
// payout proofs, discard photos) where nobody can read them without the
// app. Files saved before private storage existed are public URLs; they
// are still read and deleted from the public store, until
// cmd/move-private-files moves them.
type PrivateStorage struct {
	own    Store
	legacy pmsDomain.FileStorage
}

func NewPrivateStorage(own Store, legacy pmsDomain.FileStorage) *PrivateStorage {
	return &PrivateStorage{own: own, legacy: legacy}
}

func (s *PrivateStorage) Save(ctx context.Context, tenantID, filename string, data io.Reader) (string, error) {
	return s.own.Save(ctx, tenantID, filename, data)
}

func (s *PrivateStorage) Get(ctx context.Context, ref string) (io.ReadCloser, error) {
	if IsPrivateRef(ref) {
		return s.own.Get(ctx, ref)
	}
	return s.legacy.Get(ctx, ref)
}

func (s *PrivateStorage) Delete(ctx context.Context, ref string) error {
	if IsPrivateRef(ref) {
		return s.own.Delete(ctx, ref)
	}
	return s.legacy.Delete(ctx, ref)
}

// DeleteTenant clears the private store only; Stores.DeleteTenant clears
// the public one too.
func (s *PrivateStorage) DeleteTenant(ctx context.Context, tenantID string) error {
	return s.own.DeleteTenant(ctx, tenantID)
}

// Stores are the configured file stores. Public holds what anyone may
// see by URL (product media, theme assets, email images); Private holds
// business documents. Mover moves files saved publicly before Private
// existed (cmd/move-private-files); Archive is where it keeps the public
// copies it takes away.
type Stores struct {
	Public  Store
	Private Store
	Mover   PrivateMover
	Archive TenantPurger
}

// TenantPurger removes every file of a tenant.
type TenantPurger interface {
	DeleteTenant(ctx context.Context, tenantID string) error
}

// DeleteTenant removes every file of tenantID from both stores and the
// archive.
func (s Stores) DeleteTenant(ctx context.Context, tenantID string) error {
	err := s.Public.DeleteTenant(ctx, tenantID)
	for _, other := range []TenantPurger{s.Private, s.Archive} {
		if other == nil {
			continue
		}
		if perr := other.DeleteTenant(ctx, tenantID); perr != nil {
			err = errors.Join(err, perr)
		}
	}
	if err != nil {
		return fmt.Errorf("stores.DeleteTenant: %w", err)
	}
	return nil
}
