package integrations

import (
	"net/http"

	"github.com/gin-gonic/gin"

	genintegrations "github.com/adirkuhn/commerceos/api/integrations"
	appchannels "github.com/adirkuhn/commerceos/application/channels"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	"github.com/adirkuhn/commerceos/domain/errs"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/infrastructure/httperrs"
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

// bolActionsWired answers 501 when the actions are not wired (a test
// handler without them).
func (h *Handler) bolActionsWired(c *gin.Context) bool {
	if h.bolOfferActions == nil {
		middleware.Fail(c, http.StatusNotImplemented, "NOT_IMPLEMENTED", "bol offer actions not wired")
		return false
	}
	return true
}

func (h *Handler) UnlinkBolOffer(c *gin.Context, id genintegrations.Id, listingId genintegrations.ListingId, params genintegrations.UnlinkBolOfferParams) {
	if !h.bolActionsWired(c) {
		return
	}
	in := appchannels.UnlinkBolOfferInput{ConnectionID: id, ListingID: listingId}
	if params.OnBol != nil {
		in.OnBol = channelsDomain.BolOfferRemoval(*params.OnBol)
	}
	if err := mapError(c, h.bolOfferActions.Unlink(c.Request.Context(), in)); err != nil {
		return
	}
	middleware.OK(c, nil)
}

func (h *Handler) CreateNewBolOffer(c *gin.Context, id genintegrations.Id, listingId genintegrations.ListingId) {
	if !h.bolActionsWired(c) {
		return
	}
	var req genintegrations.NewBolOfferRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	in := appchannels.NewBolOfferInput{ConnectionID: id, ListingID: listingId}
	if req.OldOffer != nil {
		in.OldOffer = channelsDomain.BolOfferRemoval(*req.OldOffer)
	}
	res, err := h.bolOfferActions.NewOffer(c.Request.Context(), in)
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenBolOfferActionResult(res))
}

func (h *Handler) MoveBolOffer(c *gin.Context, id genintegrations.Id, listingId genintegrations.ListingId) {
	if !h.bolActionsWired(c) {
		return
	}
	var req genintegrations.MoveBolOfferRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if req.ProductId == "" {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", httperrs.ErrRequiredFieldsMissing)
		return
	}
	res, err := h.bolOfferActions.Move(c.Request.Context(), appchannels.MoveBolOfferInput{ConnectionID: id, ListingID: listingId, ProductID: req.ProductId})
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenBolOfferActionResult(res))
}

func (h *Handler) LinkBolOffer(c *gin.Context, id genintegrations.Id, productId genintegrations.ProductId) {
	if !h.bolActionsWired(c) {
		return
	}
	var req genintegrations.LinkBolOfferRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	if req.OfferId == "" {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", httperrs.ErrRequiredFieldsMissing)
		return
	}
	res, err := h.bolOfferActions.Link(c.Request.Context(), appchannels.LinkBolOfferInput{
		ConnectionID: id, ProductID: productId, VariantID: req.VariantId, OfferID: req.OfferId,
	})
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenBolOfferActionResult(res))
}

func (h *Handler) SearchBolOffers(c *gin.Context, id genintegrations.Id, params genintegrations.SearchBolOffersParams) {
	if !h.bolActionsWired(c) {
		return
	}
	var filter integrationsDomain.BolOfferFilter
	if params.Ean != nil {
		filter.EAN = *params.Ean
	}
	if params.Reference != nil {
		filter.Reference = *params.Reference
	}
	matches, err := h.bolOfferActions.Search(c.Request.Context(), id, filter)
	if err := mapError(c, err); err != nil {
		return
	}
	out := make([]genintegrations.BolOfferSearchMatch, len(matches))
	for i, m := range matches {
		out[i] = genintegrations.BolOfferSearchMatch{Offer: toGenBolLiveOffer(m.Offer)}
		if m.LinkedTo != nil {
			out[i].LinkedTo = &genintegrations.BolOfferHolder{
				ProductId: m.LinkedTo.ProductID, ProductName: m.LinkedTo.ProductName, ListingId: m.LinkedTo.ListingID, OfferId: m.LinkedTo.OfferID,
			}
		}
	}
	middleware.OK(c, out)
}

func (h *Handler) GetBolListingOffer(c *gin.Context, id genintegrations.Id, listingId genintegrations.ListingId) {
	if !h.bolActionsWired(c) {
		return
	}
	offer, err := h.bolOfferActions.Offer(c.Request.Context(), id, listingId)
	if err := mapError(c, err); err != nil {
		return
	}
	middleware.OK(c, toGenBolLiveOffer(offer))
}

func toGenBolLiveOffer(o integrationsDomain.BolOffer) genintegrations.BolLiveOffer {
	prices := make([]genintegrations.BolOfferPrice, len(o.Prices))
	for i, p := range o.Prices {
		prices[i] = genintegrations.BolOfferPrice{Quantity: p.Quantity, UnitPrice: float32(p.UnitPrice)}
	}
	return genintegrations.BolLiveOffer{
		OfferId: o.OfferID, Ean: o.EAN, Reference: o.Reference, StockAmount: o.StockAmount, Prices: prices, OnHold: o.OnHold,
	}
}

// toGenBolOfferActionResult turns the push that followed an action into
// the error body a client shows (translated by its code).
func toGenBolOfferActionResult(r appchannels.BolOfferActionResult) genintegrations.BolOfferActionResult {
	if r.PushError == nil {
		return genintegrations.BolOfferActionResult{}
	}
	e := genintegrations.BolPushError{Code: "INTERNAL", Message: r.PushError.Error()}
	if code, msg, ok := errs.CodeOf(r.PushError); ok {
		e.Code, e.Message = code, msg
		if detail, ok := errs.DetailOf(r.PushError); ok {
			e.Detail = &detail
		}
	}
	return genintegrations.BolOfferActionResult{PushError: &e}
}
