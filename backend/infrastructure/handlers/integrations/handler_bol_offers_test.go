package integrations_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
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

type stubBolOfferActions struct {
	unlink  appchannels.UnlinkBolOfferInput
	newOff  appchannels.NewBolOfferInput
	move    appchannels.MoveBolOfferInput
	link    appchannels.LinkBolOfferInput
	filter  integrationsDomain.BolOfferFilter
	result  appchannels.BolOfferActionResult
	matches []appchannels.BolOfferMatch
	offer   integrationsDomain.BolOffer
	err     error
}

func (s *stubBolOfferActions) Unlink(_ context.Context, in appchannels.UnlinkBolOfferInput) error {
	s.unlink = in
	return s.err
}
func (s *stubBolOfferActions) NewOffer(_ context.Context, in appchannels.NewBolOfferInput) (appchannels.BolOfferActionResult, error) {
	s.newOff = in
	return s.result, s.err
}
func (s *stubBolOfferActions) Move(_ context.Context, in appchannels.MoveBolOfferInput) (appchannels.BolOfferActionResult, error) {
	s.move = in
	return s.result, s.err
}
func (s *stubBolOfferActions) Link(_ context.Context, in appchannels.LinkBolOfferInput) (appchannels.BolOfferActionResult, error) {
	s.link = in
	return s.result, s.err
}
func (s *stubBolOfferActions) Search(_ context.Context, _ string, f integrationsDomain.BolOfferFilter) ([]appchannels.BolOfferMatch, error) {
	s.filter = f
	return s.matches, s.err
}
func (s *stubBolOfferActions) Offer(context.Context, string, string) (integrationsDomain.BolOffer, error) {
	return s.offer, s.err
}

func bolActionsRouter(uc *stubBolOfferActions) *gin.Engine {
	h := newBolTestHandler(&stubConnectBol{}, &stubPushProductToBol{}, &stubGetBolProductOverride{}, &stubUpsertBolProductOverride{}, &stubGetBolProductContent{}, &stubUpsertBolProductContent{}, &stubGetBolCommission{}, &stubListBolEconomicOperators{})
	h.WithBolOfferActions(uc)
	r := gin.New()
	integrationshandler.RegisterRoutes(r.Group("/api/v1"), h)
	return r
}

func TestBolOfferActionsHandler_routes(t *testing.T) {
	uc := &stubBolOfferActions{result: appchannels.BolOfferActionResult{PushError: fmt.Errorf("push: %w", channelsDomain.ErrBolMissingEAN)}}
	r := bolActionsRouter(uc)
	base := "/api/v1/integrations/connections/conn-1"

	w := doRequest(r, http.MethodDelete, base+"/bol-listings/l-1?on_bol=delete", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, appchannels.UnlinkBolOfferInput{ConnectionID: "conn-1", ListingID: "l-1", OnBol: channelsDomain.BolOfferDelete}, uc.unlink)

	w = doRequest(r, http.MethodPost, base+"/bol-listings/l-1/new-offer", map[string]any{"old_offer": "keep"})
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, channelsDomain.BolOfferKeep, uc.newOff.OldOffer)
	assert.Contains(t, w.Body.String(), `"push_error":{"code":"BOL_MISSING_EAN"`, "the push that followed is reported by code")

	w = doRequest(r, http.MethodPost, base+"/bol-listings/l-1/move", map[string]any{"product_id": "prod-2"})
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "prod-2", uc.move.ProductID)

	w = doRequest(r, http.MethodPost, base+"/bol-offers/prod-1/link", map[string]any{"offer_id": "offer-a"})
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "offer-a", uc.link.OfferID)
	assert.Equal(t, "prod-1", uc.link.ProductID)

	uc.matches = []appchannels.BolOfferMatch{{Offer: integrationsDomain.BolOffer{OfferID: "offer-a", EAN: "2000000000015", StockAmount: 4}}}
	w = doRequest(r, http.MethodGet, base+"/bol-offer-search?ean=2000000000015", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "2000000000015", uc.filter.EAN)
	assert.Contains(t, w.Body.String(), `"stock_amount":4`)

	uc.offer = integrationsDomain.BolOffer{OfferID: "offer-a", EAN: "2000000000015", Prices: []integrationsDomain.BolPrice{{Quantity: 1, UnitPrice: 9.99}}}
	w = doRequest(r, http.MethodGet, base+"/bol-listings/l-1/offer", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"unit_price":9.99`)
}

func TestBolOfferActionsHandler_errors(t *testing.T) {
	cases := []struct {
		err  error
		code int
	}{
		{channelsDomain.ErrListingNotFound, http.StatusNotFound},
		{fmt.Errorf("x: %w", channelsDomain.ErrBolOfferEANMismatch), http.StatusUnprocessableEntity},
		{channelsDomain.ErrInvalidBolOfferRemoval, http.StatusUnprocessableEntity},
		{channelsDomain.ErrBolOfferEANNotChanged, http.StatusUnprocessableEntity},
		{fmt.Errorf("%w: 500", channelsDomain.ErrBolOfferRequestFailed), http.StatusBadGateway},
	}
	for _, tc := range cases {
		r := bolActionsRouter(&stubBolOfferActions{err: tc.err})
		w := doRequest(r, http.MethodPost, "/api/v1/integrations/connections/conn-1/bol-listings/l-1/move", map[string]any{"product_id": "p"})
		assert.Equal(t, tc.code, w.Code, tc.err.Error())
	}
	r := bolActionsRouter(&stubBolOfferActions{})
	w := doRequest(r, http.MethodPost, "/api/v1/integrations/connections/conn-1/bol-listings/l-1/move", map[string]any{})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, "product_id is required")
}
