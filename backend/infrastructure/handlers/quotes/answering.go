package quotes

import (
	"net/http"

	"github.com/gin-gonic/gin"

	genquotes "github.com/adirkuhn/commerceos/api/quotes"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/quoteonline"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func (h *Handler) GetQuoteAnswering(c *gin.Context, id genquotes.Id) {
	a, err := h.uc.Documents.QuoteAnswering(c.Request.Context(), id.String())
	if err := mapError(c, err); err != nil {
		return
	}
	data := toGenAnswering(*a)
	c.JSON(http.StatusOK, genquotes.QuoteAnsweringResponse{Data: &data})
}

func (h *Handler) SignQuoteAsShop(c *gin.Context, id genquotes.Id) {
	var req genquotes.QuoteShopSignatureInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	a, err := h.uc.Documents.SignQuoteAsShop(c.Request.Context(), id.String(), req.Name, req.Signature)
	if err := mapError(c, err); err != nil {
		return
	}
	data := toGenAnswering(*a)
	c.JSON(http.StatusOK, genquotes.QuoteAnsweringResponse{Data: &data})
}

func toGenSigner(s *quotes.Signature) *genquotes.QuoteSigner {
	if s == nil {
		return nil
	}
	out := genquotes.QuoteSigner{Name: s.Name, SignedAt: s.SignedAt}
	if s.Email != "" {
		out.Email = &s.Email
	}
	if s.IP != "" {
		out.Ip = &s.IP
	}
	if s.UserAgent != "" {
		out.UserAgent = &s.UserAgent
	}
	return &out
}

func toGenAnswering(a appdocuments.QuoteAnswering) genquotes.QuoteAnswering {
	out := genquotes.QuoteAnswering{Status: genquotes.QuoteStatus(a.Status), Signing: a.Settings.Signing, ShopSignsFirst: a.Settings.ShopSignsFirst,
		LinkExpiresAt: a.Online.LinkExpiresAt, AnsweredAt: a.Online.AnsweredAt, ShopSigner: toGenSigner(a.Online.Shop),
		CustomerSigner: toGenSigner(a.Online.Customer), RejectReason: a.Online.RejectReason}
	if a.Online.Answer != "" {
		answer := genquotes.QuoteAnsweringAnswer(a.Online.Answer)
		out.Answer = &answer
	}
	return out
}

func (h *Handler) PreviewQuoteOnline(c *gin.Context, id genquotes.Id) {
	q, err := h.uc.Documents.PreviewQuote(c.Request.Context(), id.String())
	if err := mapError(c, err); err != nil {
		return
	}
	// The page's own contract (api/quoteonline) words it; this one copies it.
	data := quoteonline.ToGen(*q)
	c.JSON(http.StatusOK, gin.H{"data": data})
}
