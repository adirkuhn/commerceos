package channels_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
)

func TestNotifyBolPushRefused_tellsTheShopWithTheReasonAndLinksToTheBolCard(t *testing.T) {
	notifier := &fakeNotifier{}

	err := appchannels.NewNotifyBolPushRefusedUseCase(notifier).Execute(context.Background(), appchannels.BolPushRefusedNotice{
		ProductID: "prod-1", ProductName: "Widget", OfferEAN: eanA, EAN: eanB, Reason: "the EAN changed",
	})

	require.NoError(t, err)
	require.Len(t, notifier.calls, 1)
	n := notifier.calls[0]
	assert.Equal(t, notificationsDomain.TypeBolPushRefused, n.Type)
	assert.Equal(t, "/products/prod-1?tab=bol", n.Link)
	assert.Equal(t, map[string]any{"product": "Widget", "reason": "the EAN changed", "offer_ean": eanA, "ean": eanB}, n.Params)
}

func TestNotifyBolPushRefused_failureIsReturnedForRedelivery(t *testing.T) {
	notifier := &fakeNotifier{err: assert.AnError}

	err := appchannels.NewNotifyBolPushRefusedUseCase(notifier).Execute(context.Background(), appchannels.BolPushRefusedNotice{ProductID: "prod-1"})

	require.ErrorIs(t, err, assert.AnError)
}

func TestNotifyBolPushRefused_stockNotZeroed_saysTheOldOfferIsStillOnSale(t *testing.T) {
	notifier := &fakeNotifier{}

	err := appchannels.NewNotifyBolPushRefusedUseCase(notifier).Execute(context.Background(), appchannels.BolPushRefusedNotice{
		ProductID: "prod-1", ProductName: "Widget", OfferEAN: eanA, EAN: eanB, Reason: "the EAN changed", StockNotZeroed: true,
	})

	require.NoError(t, err)
	require.Len(t, notifier.calls, 1)
	assert.Equal(t, notificationsDomain.TypeBolPushRefusedStockKept, notifier.calls[0].Type)
	assert.Equal(t, "/products/prod-1?tab=bol", notifier.calls[0].Link)
}

// ── HandleBolPushRefusedUseCase ──────────────────────────────────────────────

type fakeStockZeroer struct {
	zeroed bool
	errs   []error // one per call, then nil
	calls  []appchannels.BolRefusedOffer
}

func (f *fakeStockZeroer) Execute(_ context.Context, in appchannels.BolRefusedOffer) (bool, error) {
	f.calls = append(f.calls, in)
	if len(f.errs) > 0 {
		err := f.errs[0]
		f.errs = f.errs[1:]
		if err != nil {
			return false, err
		}
	}
	return f.zeroed, nil
}

type fakeRefusedNotifier struct {
	notices []appchannels.BolPushRefusedNotice
	err     error
}

func (f *fakeRefusedNotifier) Execute(_ context.Context, n appchannels.BolPushRefusedNotice) error {
	if f.err != nil {
		return f.err
	}
	f.notices = append(f.notices, n)
	return nil
}

type memSteps struct{ done map[string]bool }

func (m *memSteps) IsProcessed(_ context.Context, eventID, consumer string) (bool, error) {
	return m.done[eventID+"|"+consumer], nil
}
func (m *memSteps) MarkProcessed(_ context.Context, eventID, consumer string) error {
	m.done[eventID+"|"+consumer] = true
	return nil
}

func pushRefused() appchannels.BolPushRefused {
	return appchannels.BolPushRefused{
		Offer:  appchannels.BolRefusedOffer{ListingID: "listing-1", ConnectionID: "conn-1", OfferID: "offer-a", Reason: "the EAN changed"},
		Notice: appchannels.BolPushRefusedNotice{ProductID: "prod-1", ProductName: "Widget", OfferEAN: eanA, EAN: eanB, Reason: "the EAN changed"},
	}
}

func TestHandleBolPushRefused_zeroesTheOldOfferThenTellsTheShop(t *testing.T) {
	zeroer, notifier := &fakeStockZeroer{zeroed: true}, &fakeRefusedNotifier{}
	uc := appchannels.NewHandleBolPushRefusedUseCase(&memSteps{done: map[string]bool{}}, zeroer, notifier)

	require.NoError(t, uc.Execute(context.Background(), "evt-1", pushRefused()))

	require.Len(t, zeroer.calls, 1)
	assert.Equal(t, pushRefused().Offer, zeroer.calls[0])
	require.Len(t, notifier.notices, 1)
	assert.False(t, notifier.notices[0].StockNotZeroed)
	assert.Equal(t, "prod-1", notifier.notices[0].ProductID)
}

// A failed stock update tells the shop once that the old offer is still on
// sale and is retried (the error goes back for redelivery); the retry that
// succeeds tells the shop nothing new.
func TestHandleBolPushRefused_stockUpdateFails_toldOnceAndRetried(t *testing.T) {
	zeroer, notifier := &fakeStockZeroer{zeroed: true, errs: []error{assert.AnError, assert.AnError}}, &fakeRefusedNotifier{}
	uc := appchannels.NewHandleBolPushRefusedUseCase(&memSteps{done: map[string]bool{}}, zeroer, notifier)

	require.ErrorIs(t, uc.Execute(context.Background(), "evt-1", pushRefused()), assert.AnError)
	require.ErrorIs(t, uc.Execute(context.Background(), "evt-1", pushRefused()), assert.AnError)
	require.NoError(t, uc.Execute(context.Background(), "evt-1", pushRefused()))

	assert.Len(t, zeroer.calls, 3)
	require.Len(t, notifier.notices, 1)
	assert.True(t, notifier.notices[0].StockNotZeroed)
}

// A redelivery after the offer was set to 0 (the notice failed) does not
// set it again; it only sends the notice.
func TestHandleBolPushRefused_noticeFails_retryOnlySendsTheNotice(t *testing.T) {
	zeroer, notifier := &fakeStockZeroer{zeroed: true}, &fakeRefusedNotifier{err: assert.AnError}
	uc := appchannels.NewHandleBolPushRefusedUseCase(&memSteps{done: map[string]bool{}}, zeroer, notifier)

	require.ErrorIs(t, uc.Execute(context.Background(), "evt-1", pushRefused()), assert.AnError)
	notifier.err = nil
	require.NoError(t, uc.Execute(context.Background(), "evt-1", pushRefused()))

	assert.Len(t, zeroer.calls, 1)
	require.Len(t, notifier.notices, 1)
	assert.False(t, notifier.notices[0].StockNotZeroed)
}

// The shop resolved the refusal before it was handled: nothing to set to
// 0 and nothing to tell.
func TestHandleBolPushRefused_alreadyResolved_tellsNothing(t *testing.T) {
	zeroer, notifier := &fakeStockZeroer{zeroed: false}, &fakeRefusedNotifier{}
	uc := appchannels.NewHandleBolPushRefusedUseCase(&memSteps{done: map[string]bool{}}, zeroer, notifier)

	require.NoError(t, uc.Execute(context.Background(), "evt-1", pushRefused()))
	require.NoError(t, uc.Execute(context.Background(), "evt-1", pushRefused()))

	assert.Len(t, zeroer.calls, 1)
	assert.Empty(t, notifier.notices)
}
