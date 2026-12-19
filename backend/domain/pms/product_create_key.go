package pms

import "context"

// ProductCreateKeyRepository keeps which product a create request's
// idempotency key made, so the same save sent again (its answer was lost)
// gets that product back instead of making a second one. Both run inside
// the caller's transaction.
type ProductCreateKeyRepository interface {
	// ProductForCreateKey holds key until the transaction ends -- a
	// request with the same key waits for it -- and returns the product
	// it made: "" when none.
	ProductForCreateKey(ctx context.Context, key string) (string, error)
	// RememberCreateKey keeps that key made productID.
	RememberCreateKey(ctx context.Context, key, productID string) error
}
