package channels_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type byNumberCalls struct {
	mu      sync.Mutex
	calls   []appchannels.FetchWooOrderByNumberInput
	result  *appchannels.FetchWooOrderByNumberResult
	err     error
	release chan struct{} // when set, the import waits for it
	done    chan struct{}
}

func (b *byNumberCalls) ExecuteByNumber(_ context.Context, in appchannels.FetchWooOrderByNumberInput) (*appchannels.FetchWooOrderByNumberResult, error) {
	b.mu.Lock()
	b.calls = append(b.calls, in)
	b.mu.Unlock()
	if b.release != nil {
		<-b.release
	}
	if b.done != nil {
		defer close(b.done)
	}
	return b.result, b.err
}

func (b *byNumberCalls) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.calls)
}

type shopConnections struct {
	conns []integrationsDomain.Connection
}

func (s shopConnections) ListByTenant(context.Context) ([]integrationsDomain.Connection, error) {
	return s.conns, nil
}

type connectionSchedules map[string][]channelsDomain.SyncSchedule

func (s connectionSchedules) ListByConnection(_ context.Context, id string) ([]channelsDomain.SyncSchedule, error) {
	return s[id], nil
}

// allowN lets the first n attempts of each key through.
type allowN struct {
	n    int
	seen map[string]int
	keys []string
}

func (a *allowN) Allow(key string) bool {
	if a.seen == nil {
		a.seen = map[string]int{}
	}
	a.keys = append(a.keys, key)
	a.seen[key]++
	return a.seen[key] <= a.n
}

func wooConn(id string) integrationsDomain.Connection {
	return integrationsDomain.Connection{ID: id, Provider: integrationsDomain.ProviderWooCommerce}
}

func missingOrderImport(connID, warehouse string, enabled bool) channelsDomain.SyncSchedule {
	return channelsDomain.SyncSchedule{ConnectionID: connID, EntityType: channelsDomain.SyncEntityOrders,
		Direction: channelsDomain.SyncDirectionImport, Enabled: enabled, DefaultWarehouseID: &warehouse}
}

type missingHarness struct {
	importer          *byNumberCalls
	perShop, perOrder *allowN
	conns             shopConnections
	schedules         connectionSchedules
	wait              time.Duration
}

func newMissingHarness() *missingHarness {
	return &missingHarness{
		importer: &byNumberCalls{result: &appchannels.FetchWooOrderByNumberResult{
			FetchWooOrderResult: appchannels.FetchWooOrderResult{SalesOrderID: "so-1", Created: true}}},
		perShop: &allowN{n: 20}, perOrder: &allowN{n: 1},
		conns:     shopConnections{conns: []integrationsDomain.Connection{wooConn("conn-1")}},
		schedules: connectionSchedules{"conn-1": {missingOrderImport("conn-1", "wh-1", true)}},
		wait:      time.Second,
	}
}

func (h *missingHarness) useCase(t *testing.T) *appchannels.ImportMissingWooOrderUseCase {
	return appchannels.NewImportMissingWooOrderUseCase(appchannels.ImportMissingWooOrderDeps{
		DB: newMockGormDB(t, 3), Connections: h.conns, Schedules: h.schedules, Importer: h.importer,
		PerShop: h.perShop, PerOrder: h.perOrder, Wait: h.wait,
	})
}

var shopCtx = tenant.WithTenantID(context.Background(), "tenant-1")

func TestImportMissingWooOrder_importsTheOrderFromTheShopsOrderImport(t *testing.T) {
	h := newMissingHarness()

	got := h.useCase(t).Import(shopCtx, appchannels.MissingOrderRef{Number: "CB-7", ExternalOrderID: "912"})

	assert.True(t, got)
	require.Len(t, h.importer.calls, 1)
	assert.Equal(t, appchannels.FetchWooOrderByNumberInput{
		ConnectionID: "conn-1", DefaultWarehouseID: "wh-1", Number: "CB-7", ExternalOrderID: "912",
	}, h.importer.calls[0], "the schedule's own warehouse, as the scheduled import would")
}

func TestImportMissingWooOrder_isNotHereWhenTheShopHasNoSuchOrderOrFails(t *testing.T) {
	for name, set := range map[string]func(*byNumberCalls){
		"not found": func(b *byNumberCalls) { b.result = &appchannels.FetchWooOrderByNumberResult{NotFound: true} },
		"shop down": func(b *byNumberCalls) { b.result, b.err = nil, integrationsDomain.ErrWooRequestFailed },
		"import failed": func(b *byNumberCalls) {
			b.result = &appchannels.FetchWooOrderByNumberResult{FetchWooOrderResult: appchannels.FetchWooOrderResult{Errors: []string{"x"}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newMissingHarness()
			set(h.importer)

			assert.False(t, h.useCase(t).Import(shopCtx, appchannels.MissingOrderRef{Number: "7"}))
		})
	}
}

func TestImportMissingWooOrder_asksNoShopWithoutOneOrderImport(t *testing.T) {
	for name, h := range map[string]*missingHarness{
		"no woo connection": func() *missingHarness {
			h := newMissingHarness()
			h.conns.conns = []integrationsDomain.Connection{{ID: "conn-1", Provider: integrationsDomain.ProviderMyParcel}}
			return h
		}(),
		"order import off": func() *missingHarness {
			h := newMissingHarness()
			h.schedules["conn-1"] = []channelsDomain.SyncSchedule{missingOrderImport("conn-1", "wh-1", false)}
			return h
		}(),
		"two shops": func() *missingHarness {
			h := newMissingHarness()
			h.conns.conns = append(h.conns.conns, wooConn("conn-2"))
			h.schedules["conn-2"] = []channelsDomain.SyncSchedule{missingOrderImport("conn-2", "wh-2", true)}
			return h
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			assert.False(t, h.useCase(t).Import(shopCtx, appchannels.MissingOrderRef{Number: "7"}))
			assert.Zero(t, h.importer.count())
		})
	}
}

func TestImportMissingWooOrder_asksTheShopAboutOneNumberOnceInAWhile(t *testing.T) {
	h := newMissingHarness()
	h.importer.result = &appchannels.FetchWooOrderByNumberResult{NotFound: true}
	uc := h.useCase(t)

	uc.Import(shopCtx, appchannels.MissingOrderRef{Number: "7"})
	uc.Import(shopCtx, appchannels.MissingOrderRef{Number: "7"})
	uc.Import(shopCtx, appchannels.MissingOrderRef{Number: "8"})

	assert.Equal(t, 2, h.importer.count(), "7 again is not asked")
	assert.Equal(t, []string{"tenant-1|7", "tenant-1|7", "tenant-1|8"}, h.perOrder.keys)
}

func TestImportMissingWooOrder_asksAShopAtMostItsLimit(t *testing.T) {
	h := newMissingHarness()
	h.perShop.n = 1
	uc := h.useCase(t)

	uc.Import(shopCtx, appchannels.MissingOrderRef{Number: "7"})
	got := uc.Import(shopCtx, appchannels.MissingOrderRef{Number: "8"})

	assert.False(t, got)
	assert.Equal(t, 1, h.importer.count())
	assert.Equal(t, []string{"tenant-1", "tenant-1"}, h.perShop.keys)
}

// A shop that is slow gets no longer than the wait; its order still
// arrives whole, after the answer.
func TestImportMissingWooOrder_answersInTimeAndLetsASlowImportFinish(t *testing.T) {
	h := newMissingHarness()
	h.wait = 20 * time.Millisecond
	h.importer.release, h.importer.done = make(chan struct{}), make(chan struct{})

	start := time.Now()
	got := h.useCase(t).Import(shopCtx, appchannels.MissingOrderRef{Number: "7"})

	assert.False(t, got)
	assert.Less(t, time.Since(start), 500*time.Millisecond)
	close(h.importer.release)
	select {
	case <-h.importer.done:
	case <-time.After(time.Second):
		t.Fatal("the import did not finish after the answer")
	}
}
