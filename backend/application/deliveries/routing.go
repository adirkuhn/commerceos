package deliveries

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/domain/events"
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

// RoutingUseCase keeps the shop's route planner key: saved encrypted, never
// shown again. Anyone may read whether one is set; only an owner or admin
// sets or removes it.
type RoutingUseCase struct {
	db     *gorm.DB
	keys   deliveriesDomain.RoutingKeyRepository
	shop   shopAddressSource
	outbox eventrecord.Enqueuer
	secret string
	now    func() time.Time
}

func NewRoutingUseCase(db *gorm.DB, keys deliveriesDomain.RoutingKeyRepository, shop shopAddressSource, outbox eventrecord.Enqueuer, secret string, now func() time.Time) *RoutingUseCase {
	return &RoutingUseCase{db: db, keys: keys, shop: shop, outbox: outbox, secret: secret, now: now}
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

func (uc *RoutingUseCase) SetKey(ctx context.Context, apiKey string) error {
	if !tenant.IsTenantAdmin(ctx) {
		return fmt.Errorf("setDeliveryRoutingKey: %w", deliveriesDomain.ErrSettingsForbidden)
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return fmt.Errorf("setDeliveryRoutingKey: %w", deliveriesDomain.ErrRoutingKeyRequired)
	}
	encrypted, err := crypto.Encrypt(uc.secret, apiKey)
	if err != nil {
		return fmt.Errorf("setDeliveryRoutingKey: %w", err)
	}
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if err := uc.keys.Set(ctx, encrypted, uc.now()); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.DeliveryRoutingConnected, tenant.IDFromContext(ctx))
	})
	if err != nil {
		return fmt.Errorf("setDeliveryRoutingKey: %w", err)
	}
	return nil
}

func (uc *RoutingUseCase) RemoveKey(ctx context.Context) error {
	if !tenant.IsTenantAdmin(ctx) {
		return fmt.Errorf("removeDeliveryRoutingKey: %w", deliveriesDomain.ErrSettingsForbidden)
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if err := uc.keys.Delete(ctx); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.DeliveryRoutingDisconnected, tenant.IDFromContext(ctx))
	})
	if err != nil {
		return fmt.Errorf("removeDeliveryRoutingKey: %w", err)
	}
	return nil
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
