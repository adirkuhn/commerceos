package repositories

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/internal/tenant"
)

// LockEmail holds, until the caller's transaction ends, a lock on one
// buyer's email in the current shop (case and spaces ignored): another
// import of that buyer waits here, then finds the customer this one made.
func (r *CustomerRepo) LockEmail(ctx context.Context, email string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	err = tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended('customers.email:' || ? || ':' || LOWER(TRIM(?)), 0))`,
		tenant.IDFromContext(ctx), email).Error
	if err != nil {
		return fmt.Errorf("customerRepo.LockEmail: %w", err)
	}
	return nil
}
