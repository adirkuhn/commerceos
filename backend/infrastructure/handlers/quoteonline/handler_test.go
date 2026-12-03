package quoteonline_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genonline "github.com/adirkuhn/commerceos/api/quoteonline"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/quotes"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/quoteonline"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

const token = "abcdefghijklmnopqrstuvwxyz012345"

type stub struct {
	gotToken string
	gotIn    appdocuments.AnswerInput
	gotWhy   string
	err      error
}

func sample() *appdocuments.PublicQuote {
	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	return &appdocuments.PublicQuote{Status: quotes.StatusSent, Document: documents.Document{Kind: documents.KindQuote, Number: "Q-0007", Language: "nl", Date: &day,
		Sender: documents.Sender{Party: documents.Party{Name: "Example Shop"}, Email: "shop@example.com"}, Recipient: documents.Party{Name: "Beispiel GmbH"},
		Currency: "EUR", Lines: []documents.Line{{Description: "Koffie", QuantityMilli: 2000, UnitPriceMinor: 1250, VATRateBasisPoints: 900, AmountMinor: 2500}},
		Net: 2500, VAT: 225, Gross: 2725}}
}

func (s *stub) OpenQuote(_ context.Context, token string) (*appdocuments.PublicQuote, error) {
	s.gotToken = token
	if s.err != nil {
		return nil, s.err
	}
	return sample(), nil
}

func (s *stub) OpenQuotePDF(_ context.Context, token string) (*appdocuments.File, error) {
	s.gotToken = token
	if s.err != nil {
		return nil, s.err
	}
	return &appdocuments.File{Name: "offerte-Q-0007.pdf", Data: []byte("%PDF-q")}, nil
}

func (s *stub) AcceptQuote(_ context.Context, token string, in appdocuments.AnswerInput) (*appdocuments.PublicQuote, error) {
	s.gotToken, s.gotIn = token, in
	if s.err != nil {
		return nil, s.err
	}
	q := sample()
	q.Status, q.Online = quotes.StatusAccepted, quotes.Online{Answer: quotes.Accepted, Customer: &quotes.Signature{Name: "Jan Voorbeeld"}}
	return q, nil
}

func (s *stub) RejectQuote(_ context.Context, token, reason string) (*appdocuments.PublicQuote, error) {
	s.gotToken, s.gotWhy = token, reason
	if s.err != nil {
		return nil, s.err
	}
	q := sample()
	q.Status, q.Online = quotes.StatusRejected, quotes.Online{Answer: quotes.Rejected}
	return q, nil
}

func router(t *testing.T, s *stub, limit int) *gin.Engine {
	t.Helper()
	spec, err := genonline.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	handler.Register(g, s, middleware.NewIPRateLimiter(limit, time.Minute))
	return r
}

func do(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "test-browser")
	req.RemoteAddr = "192.0.2.1:1234"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestOpenQuote_WithoutALogin(t *testing.T) {
	s := &stub{}

	w := do(router(t, s, 10), http.MethodGet, "/api/v1/public/quotes/"+token, "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, token, s.gotToken)
	body := w.Body.String()
	assert.Contains(t, body, `"number":"Q-0007"`)
	assert.Contains(t, body, `"language":"nl"`)
	assert.Contains(t, body, `"answerable":true`)
	assert.Contains(t, body, `"gross_minor":2725`)
}

func TestOpenQuote_WrongLinkIs404(t *testing.T) {
	w := do(router(t, &stub{err: quotes.ErrLinkNotFound}, 10), http.MethodGet, "/api/v1/public/quotes/"+token, "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "QUOTE_LINK_NOT_FOUND")

	w = do(router(t, &stub{}, 10), http.MethodGet, "/api/v1/public/quotes/short", "")
	assert.Equal(t, http.StatusBadRequest, w.Code, "the contract knows a token's shape")
}

func TestOpenQuotePdf(t *testing.T) {
	w := do(router(t, &stub{}, 10), http.MethodGet, "/api/v1/public/quotes/"+token+"/pdf", "")

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/pdf", w.Header().Get("Content-Type"))
	assert.Equal(t, "%PDF-q", w.Body.String())
}

func TestAcceptQuote_KeepsWhereFrom(t *testing.T) {
	s := &stub{}

	w := do(router(t, s, 10), http.MethodPost, "/api/v1/public/quotes/"+token+"/accept",
		`{"name":"Jan Voorbeeld","email":"jan@example.com","signature":"data:image/png;base64,AAAA"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, appdocuments.AnswerInput{Name: "Jan Voorbeeld", Email: "jan@example.com", Signature: "data:image/png;base64,AAAA",
		IP: "192.0.2.1", UserAgent: "test-browser"}, s.gotIn)
	assert.Contains(t, w.Body.String(), `"answer":"accepted"`)
	assert.Contains(t, w.Body.String(), `"signer_name":"Jan Voorbeeld"`)

	for err, want := range map[error]int{quotes.ErrQuoteAnswered: 422, quotes.ErrSignature: 422, quotes.ErrSignerEmail: 422, quotes.ErrLinkNotFound: 404} {
		w := do(router(t, &stub{err: err}, 10), http.MethodPost, "/api/v1/public/quotes/"+token+"/accept", `{"name":"a","email":"b","signature":"c"}`)
		assert.Equal(t, want, w.Code, err.Error())
	}
}

func TestRejectQuote(t *testing.T) {
	s := &stub{}

	w := do(router(t, s, 10), http.MethodPost, "/api/v1/public/quotes/"+token+"/reject", `{"reason":"Te duur"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "Te duur", s.gotWhy)
	assert.Contains(t, w.Body.String(), `"answer":"rejected"`)

	w = do(router(t, s, 10), http.MethodPost, "/api/v1/public/quotes/"+token+"/reject", `{}`)
	require.Equal(t, http.StatusOK, w.Code, "a reason is optional")
	assert.Empty(t, s.gotWhy)
}

func TestRateLimitedPerIP(t *testing.T) {
	r := router(t, &stub{}, 2)
	assert.Equal(t, http.StatusOK, do(r, http.MethodGet, "/api/v1/public/quotes/"+token, "").Code)
	assert.Equal(t, http.StatusOK, do(r, http.MethodGet, "/api/v1/public/quotes/"+token, "").Code)
	w := do(r, http.MethodGet, "/api/v1/public/quotes/"+token, "")
	assert.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.Contains(t, w.Body.String(), "RATE_LIMITED")
}
