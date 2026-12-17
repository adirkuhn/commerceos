package integrations_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	integrationshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/integrations"
)

type stubBolOfferLinks struct {
	links []appchannels.BolOfferLink
	err   error
}

func (s *stubBolOfferLinks) List(context.Context, string, string) ([]appchannels.BolOfferLink, error) {
	return s.links, s.err
}

func bolOffersRouter(links *stubBolOfferLinks) *gin.Engine {
	h := newBolTestHandler(&stubConnectBol{}, &stubPushProductToBol{}, &stubGetBolProductOverride{}, &stubUpsertBolProductOverride{}, &stubGetBolProductContent{}, &stubUpsertBolProductContent{}, &stubGetBolCommission{}, &stubListBolEconomicOperators{})
	h.WithBolOfferLinks(links)
	r := gin.New()
	integrationshandler.RegisterRoutes(r.Group("/api/v1"), h)
	return r
}

func TestListBolOfferLinksHandler(t *testing.T) {
	r := bolOffersRouter(&stubBolOfferLinks{links: []appchannels.BolOfferLink{
		{SKUCode: "W-1", EAN: "2000000000022", State: channelsDomain.BolOfferEANChangedState,
			Listing:          &channelsDomain.ProductChannelListing{ID: "l-1", ExternalID: "offer-a", ExternalEAN: "2000000000015", SyncStatus: channelsDomain.SyncStatusError},
			OfferEANProducts: []appchannels.ProductRef{{ProductID: "p-2", ProductName: "Gadget"}}},
		{SKUCode: "W-2", EAN: "2000000000039", State: channelsDomain.BolOfferLinkedElsewhere,
			HeldBy: &appchannels.BolOfferHolder{ProductRef: appchannels.ProductRef{ProductID: "p-3", ProductName: "Other"}, ListingID: "l-3", OfferID: "offer-c"}},
	}})

	w := doRequest(r, http.MethodGet, "/api/v1/integrations/connections/conn-1/bol-offers/prod-1", nil)

	require.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, `"state":"ean_changed"`)
	assert.Contains(t, body, `"external_ean":"2000000000015"`)
	assert.Contains(t, body, `"offer_ean_products":[{"product_id":"p-2","product_name":"Gadget"}]`)
	assert.Contains(t, body, `"state":"linked_elsewhere"`)
	assert.Contains(t, body, `"held_by":{"listing_id":"l-3","offer_id":"offer-c","product_id":"p-3","product_name":"Other"}`)
}

func TestListBolOfferLinksHandler_unknownProduct(t *testing.T) {
	r := bolOffersRouter(&stubBolOfferLinks{err: pmsDomain.ErrProductNotFound})
	w := doRequest(r, http.MethodGet, "/api/v1/integrations/connections/conn-1/bol-offers/prod-9", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}
