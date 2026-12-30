package channels

import (
	"context"
	"log"
	"time"

	"gorm.io/gorm"

	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// MissingOrderRef names a shop order CommerceOS has not imported yet: the
// number its customer sees and, when the shop knows it, its own id.
type MissingOrderRef struct {
	Number          string
	ExternalOrderID string
}

type byNumberImporter interface {
	ExecuteByNumber(ctx context.Context, in FetchWooOrderByNumberInput) (*FetchWooOrderByNumberResult, error)
}

type shopConnectionLister interface {
	ListByTenant(ctx context.Context) ([]integrationsDomain.Connection, error)
}

type connectionScheduleLister interface {
	ListByConnection(ctx context.Context, connectionID string) ([]channelsDomain.SyncSchedule, error)
}

// attemptLimiter lets at most so many attempts of one key through a while.
type attemptLimiter interface {
	Allow(key string) bool
}

// ImportMissingWooOrderDeps is what fetching one missing order needs.
type ImportMissingWooOrderDeps struct {
	DB          *gorm.DB
	Connections shopConnectionLister
	Schedules   connectionScheduleLister
	Importer    byNumberImporter
	// PerShop bounds the shop calls of one shop (key: tenant id); PerOrder
	// those about one order number (key: tenant id|number), so made-up
	// numbers cannot flood the shop.
	PerShop, PerOrder attemptLimiter
	// Wait is the most the caller waits for the shop and the import.
	Wait time.Duration
}

// ImportMissingWooOrderUseCase imports, on demand, one order the shop has
// and CommerceOS does not yet (#384): a customer asks for their WhatsApp
// link the moment they paid, before the scheduled import came by. It goes
// through the scheduled import's own order import, from the shop's one
// enabled order import and its warehouse, so the two never differ and
// never make the order twice.
type ImportMissingWooOrderUseCase struct{ d ImportMissingWooOrderDeps }

func NewImportMissingWooOrderUseCase(d ImportMissingWooOrderDeps) *ImportMissingWooOrderUseCase {
	return &ImportMissingWooOrderUseCase{d: d}
}

// Import reports whether the order is here now. False when it may not ask
// the shop now, the shop has no order with exactly that number, fails, or
// takes longer than Wait: an import still running then finishes on its own
// and the order arrives a little later.
func (uc *ImportMissingWooOrderUseCase) Import(ctx context.Context, ref MissingOrderRef) bool {
	shop := tenant.IDFromContext(ctx)
	if ref.Number == "" || !uc.d.PerOrder.Allow(shop+"|"+ref.Number) || !uc.d.PerShop.Allow(shop) {
		return false
	}
	schedule, err := uc.orderImport(ctx)
	if err != nil {
		log.Printf("importMissingWooOrder: shop %s: order import: %v", shop, err)
		return false
	}
	if schedule == nil {
		return false
	}
	in := FetchWooOrderByNumberInput{ConnectionID: schedule.ConnectionID, Number: ref.Number, ExternalOrderID: ref.ExternalOrderID}
	if schedule.DefaultWarehouseID != nil {
		in.DefaultWarehouseID = *schedule.DefaultWarehouseID
	}

	done := make(chan bool, 1)
	go func() {
		// Its own time for the shop, from a context the request's end does
		// not cancel: what the shop answered in time is imported whole.
		shopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), uc.d.Wait)
		defer cancel()
		done <- uc.importOne(shopCtx, shop, in)
	}()
	select {
	case here := <-done:
		return here
	case <-time.After(uc.d.Wait):
		return false
	case <-ctx.Done():
		return false
	}
}

func (uc *ImportMissingWooOrderUseCase) importOne(ctx context.Context, shop string, in FetchWooOrderByNumberInput) bool {
	result, err := uc.d.Importer.ExecuteByNumber(ctx, in)
	switch {
	case err != nil:
		log.Printf("importMissingWooOrder: shop %s: %v", shop, err)
		return false
	case result.NotFound:
		return false
	case len(result.Errors) > 0:
		log.Printf("importMissingWooOrder: shop %s: order %s: %v", shop, result.ExternalOrderID, result.Errors)
		return false
	}
	return result.SalesOrderID != ""
}

// orderImport is the shop's one enabled Woo order import; nil when it has
// none, or more than one (which shop's order the number is, is unsure).
func (uc *ImportMissingWooOrderUseCase) orderImport(ctx context.Context) (*channelsDomain.SyncSchedule, error) {
	var found []channelsDomain.SyncSchedule
	err := tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		conns, err := uc.d.Connections.ListByTenant(ctx)
		if err != nil {
			return err
		}
		for _, c := range conns {
			if c.Provider != integrationsDomain.ProviderWooCommerce {
				continue
			}
			schedules, err := uc.d.Schedules.ListByConnection(ctx, c.ID)
			if err != nil {
				return err
			}
			for _, s := range schedules {
				if s.Enabled && s.EntityType == channelsDomain.SyncEntityOrders && s.Direction == channelsDomain.SyncDirectionImport {
					found = append(found, s)
				}
			}
		}
		return nil
	})
	if err != nil || len(found) != 1 {
		return nil, err
	}
	return &found[0], nil
}
