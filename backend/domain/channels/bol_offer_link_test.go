package channels_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/channels"
)

func TestBolOfferLinkStateOf(t *testing.T) {
	const a, b = "2000000000015", "2000000000022"
	linkedTo := func(ean string) *channels.ProductChannelListing {
		return &channels.ProductChannelListing{ID: "l-1", ExternalID: "offer-1", ExternalEAN: ean}
	}
	other := &channels.ProductChannelListing{ID: "l-2", ProductID: "p-2", ExternalID: "offer-2", ExternalEAN: a}

	assert.Equal(t, channels.BolOfferLinked, channels.BolOfferLinkStateOf(linkedTo(a), a, nil))
	assert.Equal(t, channels.BolOfferLinked, channels.BolOfferLinkStateOf(linkedTo(""), b, nil), "an offer EAN not known yet is no change")
	assert.Equal(t, channels.BolOfferLinked, channels.BolOfferLinkStateOf(linkedTo(a), "", nil), "no EAN now: nothing to compare")
	assert.Equal(t, channels.BolOfferEANChangedState, channels.BolOfferLinkStateOf(linkedTo(a), b, nil))
	assert.Equal(t, channels.BolOfferLinkedElsewhere, channels.BolOfferLinkStateOf(nil, a, other))
	assert.Equal(t, channels.BolOfferNotLinked, channels.BolOfferLinkStateOf(nil, a, nil))
}
