package paydedupe

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/dedupe"
)

// Kind is what a payment pays: a sales invoice or an incoming document.
type Kind string

const (
	OnInvoice  Kind = "invoice"
	OnIncoming Kind = "incoming"
)

// Entity is the kind's payments' name in dedupe.Ref.
func (k Kind) Entity() string {
	if k == OnIncoming {
		return IncomingEntity
	}
	return InvoiceEntity
}

// Refs keeps the ids sources gave payments (external_refs). Every call
// runs in the caller's tenant transaction.
type Refs interface {
	Lookup(ctx context.Context, entity, source, connectionID string, externalIDs []string) (map[string]string, error)
	Add(ctx context.Context, refs []dedupe.Ref) error
	// RefsOf maps each of the records ids (of entity) to its refs.
	RefsOf(ctx context.Context, entity string, ids []string) (map[string][]dedupe.Ref, error)
}

// Store is what listing and merging payments recorded twice reads and
// writes. Every call runs in the caller's tenant transaction.
type Store interface {
	Refs
	// Suspects are the ids of kind's documents, at most limit, that have
	// two payments of one amount dated at most WindowDays apart, not each
	// matched with its own bank transaction: an index scan of payments by
	// document, the candidates Suspected then judges.
	Suspects(ctx context.Context, kind Kind, limit int) ([]string, error)
	// Remove deletes the payment dropID of kind, its refs moved onto
	// keepID (and, on an incoming document, the supplier payment batch
	// item it paid when keepID has none and both are matched with one
	// bank transaction).
	Remove(ctx context.Context, kind Kind, keepID, dropID string) error
	// BookedOn reads the dates of the journal entries, not reversed, that
	// sources (type:id, as posting names them) posted.
	BookedOn(ctx context.Context, sources []string) ([]time.Time, error)
}
