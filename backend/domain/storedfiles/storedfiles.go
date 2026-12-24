// Package storedfiles describes the business documents kept in file
// storage (incoming documents, external invoice originals, purchase order
// documents, receiving invoices, payout proofs, discard photos) and moving
// the ones saved publicly, before private storage existed, into it.
package storedfiles

import (
	"context"
	"errors"
	"strings"
)

// PrivatePrefix starts every reference of a privately stored file.
const PrivatePrefix = "private:"

// IsPrivate reports whether value refers to a privately stored file.
func IsPrivate(value string) bool { return strings.HasPrefix(value, PrivatePrefix) }

// ErrNotMovable: the value is not a public file of the row's tenant that
// this storage saved (another host's URL, another tenant's key).
var ErrNotMovable = errors.New("not a public file of this tenant")

// Location is one column a business document's stored file is kept in.
type Location string

const (
	IncomingAttachment      Location = "incoming_document_attachments.url"
	IncomingThumbnail       Location = "incoming_file_thumbnails.url"
	ExternalInvoiceOriginal Location = "invoices.file_url"
	PurchaseOrderDocument   Location = "purchase_order_documents.file_url"
	ReceivingInvoice        Location = "receiving_records.invoice_file_url"
	PayoutFile              Location = "delivery_payout_files.url"
	DiscardPhoto            Location = "discard_records.photo_url"
)

// Locations are every column that keeps a private file.
var Locations = []Location{
	IncomingAttachment, IncomingThumbnail, ExternalInvoiceOriginal, PurchaseOrderDocument,
	ReceivingInvoice, PayoutFile, DiscardPhoto,
}

// Ref is one row's stored file.
type Ref struct {
	Location Location
	TenantID string
	// Key is the row's own key (its id; tenant and sha256 for a
	// thumbnail), the cursor lists continue after.
	Key string
	// OwnerID is the entity the file belongs to (the incoming document,
	// the payout, the record itself), for its event; empty for a
	// thumbnail, which is a picture made from a file, not an entity's.
	OwnerID string
	// RowID is the row's id when it is not the owner (an attachment of a
	// document, a file of a payout).
	RowID string
	Value string
}

// Repository reads and changes the rows that keep stored files. Lists run
// across tenants (super admin); Replace runs as the row's tenant.
type Repository interface {
	// ListPublic is up to limit rows of loc whose file is not private,
	// ordered by Key, after the key after ("" for the first).
	ListPublic(ctx context.Context, loc Location, after string, limit int) ([]Ref, error)
	// ListPrivate is the same for rows whose file is private.
	ListPrivate(ctx context.Context, loc Location, after string, limit int) ([]Ref, error)
	// Replace points the row at value, only if it still points at
	// ref.Value; false when it no longer does.
	Replace(ctx context.Context, ref Ref, value string) (bool, error)
	// CountReferences is how many rows, in every location, keep value.
	CountReferences(ctx context.Context, value string) (int64, error)
}

// Mover copies a public file into private storage under the same key.
type Mover interface {
	// PrivateRef is the reference url's file gets in private storage, or
	// ErrNotMovable; nothing is copied.
	PrivateRef(tenantID, url string) (string, error)
	// CopyToPrivate copies url's file (saved for tenantID) into private
	// storage and returns its reference. The public copy stays.
	CopyToPrivate(ctx context.Context, tenantID, url string) (string, error)
	// ArchivePublic moves the public copy of the private file ref into
	// private storage, under old-public/ (kept, never served); a public
	// copy already gone is not an error.
	ArchivePublic(ctx context.Context, ref string) error
	// PublicURL is the URL the public copy of ref has (or had).
	PublicURL(ref string) string
}
