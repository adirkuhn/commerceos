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
