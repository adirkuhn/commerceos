package deliveries

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ShopAddress is where the shop's routes start and end: its sender
// address. Label is the address as one line ("Kerkstraat 2, 1000 AA
// Amsterdam, NL"), as a map link takes it.
type ShopAddress struct {
	Place deliveriesDomain.Place
	Label string
}

// shopAddressSource is the shop's sender address; nil when none is set.
// Runs inside the caller's transaction.
type shopAddressSource interface {
	ShopAddress(ctx context.Context) (*ShopAddress, error)
}

// RoutingStatus is whether a route planner is connected, and where routes
// start (nil when the shop has no sender address).
type RoutingStatus struct {
	Connected bool
	Start     *ShopAddress
}

// RoutingUseCase says whether the shop's route planner is connected (on
// the Integrations page) and where routes start.
type RoutingUseCase struct {
	db   *gorm.DB
	keys deliveriesDomain.RoutingKeyRepository
	shop shopAddressSource
}

func NewRoutingUseCase(db *gorm.DB, keys deliveriesDomain.RoutingKeyRepository, shop shopAddressSource) *RoutingUseCase {
	return &RoutingUseCase{db: db, keys: keys, shop: shop}
}

func (uc *RoutingUseCase) Status(ctx context.Context) (*RoutingStatus, error) {
	var out RoutingStatus
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		key, err := uc.keys.Get(ctx)
		if err != nil {
			return err
		}
		out.Connected = key != ""
		out.Start, err = uc.shop.ShopAddress(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getDeliveryRouting: %w", err)
	}
	return &out, nil
}

// apiKey is the saved key in plain text; ErrRoutingNotConnected when none.
func apiKey(ctx context.Context, keys deliveriesDomain.RoutingKeyRepository, secret string) (string, error) {
	encrypted, err := keys.Get(ctx)
	if err != nil {
		return "", err
	}
	if encrypted == "" {
		return "", deliveriesDomain.ErrRoutingNotConnected
	}
	return crypto.Decrypt(secret, encrypted)
}
