package integrations

import (
	"net/http"

	"github.com/gin-gonic/gin"

	genintegrations "github.com/adirkuhn/commerceos/api/integrations"
	appchannels "github.com/adirkuhn/commerceos/application/channels"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func (h *Handler) ListBolOfferLinks(c *gin.Context, id genintegrations.Id, productId genintegrations.ProductId) {
	if h.bolOfferLinks == nil {
		middleware.Fail(c, http.StatusNotImplemented, "NOT_IMPLEMENTED", "bol offer links not wired")
		return
	}
	links, err := h.bolOfferLinks.List(c.Request.Context(), productId, id)
	if err := mapError(c, err); err != nil {
		return
	}
	out := make([]genintegrations.BolOfferLink, len(links))
	for i, l := range links {
		out[i] = toGenBolOfferLink(l)
	}
	middleware.OK(c, out)
}

func toGenBolOfferLink(l appchannels.BolOfferLink) genintegrations.BolOfferLink {
	out := genintegrations.BolOfferLink{
		VariantId: l.VariantID, SkuCode: l.SKUCode, Ean: l.EAN,
		State:            genintegrations.BolOfferLinkState(l.State),
		OfferEanProducts: make([]genintegrations.BolOfferProductRef, len(l.OfferEANProducts)),
	}
	for i, p := range l.OfferEANProducts {
		out.OfferEanProducts[i] = genintegrations.BolOfferProductRef{ProductId: p.ProductID, ProductName: p.ProductName}
	}
	if l.Listing != nil {
		listing := toGenListing(*l.Listing)
		out.Listing = &listing
	}
	if l.HeldBy != nil {
		out.HeldBy = &genintegrations.BolOfferHolder{
			ProductId: l.HeldBy.ProductID, ProductName: l.HeldBy.ProductName, ListingId: l.HeldBy.ListingID, OfferId: l.HeldBy.OfferID,
		}
	}
	if l.LastPush != nil {
		entry := toGenSyncLogEntry(*l.LastPush)
		out.LastPush = &entry
	}
	return out
}
