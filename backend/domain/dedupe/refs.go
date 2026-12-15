package dedupe

import "context"

// Ref is the id one source gave a stored record: the shop's customer 12
// in a web shop, a contact in a bookkeeping import. Entity names the kind
// of record (customer, supplier, later invoice, payment...); ConnectionID
// tells two connections of one source apart ("" when the source has
// only one per shop).
type Ref struct {
	Entity       string
	EntityID     string
	Source       string
	ConnectionID string
	ExternalID   string
}

// RefStore keeps the ids every source gave stored records, so the next
// run of any source finds the record it delivered before, also when that
// record was first stored from another source or merged into another one.
// A source's id names one record of a kind. Every call runs in the
// caller's tenant transaction.
type RefStore interface {
	// Lookup maps those of externalIDs that source (on connectionID) gave
	// a record of entity to that record's id.
	Lookup(ctx context.Context, entity, source, connectionID string, externalIDs []string) (map[string]string, error)
	// Add keeps refs; a source's id already kept stays on its record.
	Add(ctx context.Context, refs []Ref) error
	// Of is every id the sources gave the record.
	Of(ctx context.Context, entity, entityID string) ([]Ref, error)
}
