// Package dedupe is the port every import uses before it stores a record:
// find what is already stored, from any source, so the import links to it
// instead of storing the same real-world thing twice. Each kind of record
// (bank transactions today) has its own Finder with its own rules.
package dedupe

import "context"

// Match says the candidate at Index is the stored record ID.
type Match struct {
	Index int
	ID    string
}

// Finder finds which of a batch of records about to be stored are already
// stored, delivered by another source. A stored record is matched at most
// once per batch, so two genuinely equal candidates are not both folded
// onto one stored record.
type Finder[C any] interface {
	FindExisting(ctx context.Context, candidates []C) ([]Match, error)
}
