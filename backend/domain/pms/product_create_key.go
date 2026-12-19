package pms

import (
	"context"
	"time"
)

// ProductCreateKey is a create request's idempotency key, in its scope:
// each user's keys are their own (and each tenant's, by RLS).
type ProductCreateKey struct {
	UserID string
	Key    string
}

// ProductMadeWithKey is what a create request's key made: the product,
// and the fingerprint of what the request asked for, so the key sent
// again with another request is told apart (ErrProductCreateKeyReused).
type ProductMadeWithKey struct {
	ProductID   string
	Fingerprint string
}

// ProductCreateKeyTTL is how long a key is kept: long enough for a save
// whose answer was lost to be sent again, after which it is forgotten.
const ProductCreateKeyTTL = 24 * time.Hour

// ProductCreateKeyRepository keeps which product a create request's
// idempotency key made, so the same save sent again (its answer was lost)
// gets that product back instead of making a second one. Both run inside
// the caller's transaction.
type ProductCreateKeyRepository interface {
	// ProductForCreateKey holds key until the transaction ends -- a
	// request with the same key waits for it -- and returns what it made
	// within ProductCreateKeyTTL: the zero value when nothing.
	ProductForCreateKey(ctx context.Context, key ProductCreateKey) (ProductMadeWithKey, error)
	// RememberCreateKey keeps what key made. The tenant's keys older than
	// ProductCreateKeyTTL are forgotten first.
	RememberCreateKey(ctx context.Context, key ProductCreateKey, made ProductMadeWithKey) error
}
