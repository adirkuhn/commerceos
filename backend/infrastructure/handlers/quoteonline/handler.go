// Package quoteonline wires the public quote answering API
// (api/quoteonline): a customer opens a quote by its link's token, reads
// it and accepts or declines it. No JWT; rate limited per IP.
package quoteonline

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genonline "github.com/adirkuhn/commerceos/api/quoteonline"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
	"github.com/adirkuhn/commerceos/infrastructure/httperrs"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// answering is application/documents' quote answering.
type answering interface {
	OpenQuote(ctx context.Context, token string) (*appdocuments.PublicQuote, error)
	OpenQuotePDF(ctx context.Context, token string) (*appdocuments.File, error)
	AcceptQuote(ctx context.Context, token string, in appdocuments.AnswerInput) (*appdocuments.PublicQuote, error)
	RejectQuote(ctx context.Context, token, reason string) (*appdocuments.PublicQuote, error)
}

type Handler struct{ uc answering }

func NewHandler(uc answering) *Handler { return &Handler{uc: uc} }

var _ genonline.ServerInterface = (*Handler)(nil)

// Register mounts the API on rg, each request counted against limiter
// by IP.
func Register(rg gin.IRouter, uc answering, limiter *middleware.IPRateLimiter) {
	genonline.RegisterHandlersWithOptions(rg, NewHandler(uc), genonline.GinServerOptions{
		Middlewares: []genonline.MiddlewareFunc{func(c *gin.Context) {
			if !limiter.Allow(c.ClientIP()) {
				middleware.FailErr(c, http.StatusTooManyRequests, "RATE_LIMITED", httperrs.ErrRateLimited)
			}
		}},
	})
}

func (h *Handler) OpenQuote(c *gin.Context, token genonline.Token) {
	q, err := h.uc.OpenQuote(c.Request.Context(), token)
	h.answer(c, q, err)
}

func (h *Handler) OpenQuotePdf(c *gin.Context, token genonline.Token) {
	f, err := h.uc.OpenQuotePDF(c.Request.Context(), token)
	if fail(c, err) {
		return
	}
	documents.WritePDF(c, f)
}

func (h *Handler) AcceptQuote(c *gin.Context, token genonline.Token) {
	var req genonline.AcceptInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	q, err := h.uc.AcceptQuote(c.Request.Context(), token, appdocuments.AnswerInput{Name: req.Name, Email: req.Email, Signature: req.Signature,
		IP: c.ClientIP(), UserAgent: c.Request.UserAgent()})
	h.answer(c, q, err)
}

func (h *Handler) RejectQuote(c *gin.Context, token genonline.Token) {
	var req genonline.RejectInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	reason := ""
	if req.Reason != nil {
		reason = *req.Reason
	}
	q, err := h.uc.RejectQuote(c.Request.Context(), token, reason)
	h.answer(c, q, err)
}

func (h *Handler) answer(c *gin.Context, q *appdocuments.PublicQuote, err error) {
	if fail(c, err) {
		return
	}
	data := ToGen(*q)
	c.JSON(http.StatusOK, genonline.PublicQuoteResponse{Data: &data})
}

func fail(c *gin.Context, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, quotes.ErrLinkNotFound), errors.Is(err, quotes.ErrQuoteNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", quotes.ErrLinkNotFound)
	case errors.Is(err, quotes.ErrQuoteAnswered), errors.Is(err, quotes.ErrSignerName), errors.Is(err, quotes.ErrSignerEmail),
		errors.Is(err, quotes.ErrSignature), errors.Is(err, quotes.ErrRejectReason):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		log.Printf("quoteonline: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return true
}

// ToGen is a quote as its customer sees it, in the API's words.
func ToGen(p appdocuments.PublicQuote) genonline.PublicQuote {
	d := p.Document
	lines := make([]genonline.PublicQuoteLine, len(d.Lines))
	for i, l := range d.Lines {
		lines[i] = genonline.PublicQuoteLine{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor,
			VatRateBasisPoints: l.VATRateBasisPoints, AmountMinor: l.AmountMinor}
	}
	out := genonline.PublicQuote{Number: d.Number, Language: d.Language, Reference: d.Reference, ShopName: d.Sender.Name, ShopEmail: d.Sender.Email,
		CustomerName: d.Recipient.Name, Currency: d.Currency, PricesIncludeTax: d.PricesIncludeTax, Lines: lines,
		NetMinor: d.Net, VatMinor: d.VAT, GrossMinor: d.Gross, Notes: d.Notes, Status: genonline.PublicQuoteStatus(p.Status),
		Answerable: p.Answerable(), AnsweredAt: p.Online.AnsweredAt}
	if d.Date != nil {
		out.QuoteDate = openapi_types.Date{Time: *d.Date}
	}
	if d.ValidUntil != nil {
		out.ValidUntil = &openapi_types.Date{Time: *d.ValidUntil}
	}
	if p.Online.Answer != "" {
		a := genonline.PublicQuoteAnswer(p.Online.Answer)
		out.Answer = &a
	}
	if p.Online.Customer != nil {
		out.SignerName = p.Online.Customer.Name
	}
	return out
}
