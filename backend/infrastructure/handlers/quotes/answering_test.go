package quotes_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	appquotes "github.com/adirkuhn/commerceos/application/quotes"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

func answeringSample() *appdocuments.QuoteAnswering {
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	exp := at.Add(30 * 24 * time.Hour)
	return &appdocuments.QuoteAnswering{Status: quotes.StatusAccepted, Settings: workflows.QuoteSettings{Signing: true, LinkDays: 30, ShopSignsFirst: true},
		Online: quotes.Online{LinkExpiresAt: &exp, Answer: quotes.Accepted, AnsweredAt: &at,
			Shop:     &quotes.Signature{Name: "Example Shop B.V.", SignedAt: at.Add(-time.Hour), SignedBy: "user-1"},
			Customer: &quotes.Signature{Name: "Jan Voorbeeld", Email: "jan@example.com", IP: "192.0.2.1", UserAgent: "test", SignedAt: at}}}
}

func TestGetQuoteAnswering(t *testing.T) {
	s := &stubs{answering: answeringSample()}

	w := do(t, newRouter(t, s), http.MethodGet, "/api/v1/quotes/"+quoteID+"/answering", "", true)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	body := w.Body.String()
	assert.Contains(t, body, `"status":"accepted"`)
	assert.Contains(t, body, `"answer":"accepted"`)
	assert.Contains(t, body, `"shop_signs_first":true`)
	assert.Contains(t, body, `"customer_signer":{"email":"jan@example.com","ip":"192.0.2.1","name":"Jan Voorbeeld"`)
	assert.NotContains(t, body, "token")
	assert.Equal(t, quoteID, s.gotID)
}

func TestSignQuoteAsShop(t *testing.T) {
	s := &stubs{answering: answeringSample()}

	w := do(t, newRouter(t, s), http.MethodPost, "/api/v1/quotes/"+quoteID+"/shop-signature", `{"name":"Example Shop","signature":"data:image/png;base64,AAAA"}`, true)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "Example Shop|data:image/png;base64,AAAA", s.gotSigner)

	for err, want := range map[error]int{quotes.ErrShopSignsFirst: 422, quotes.ErrSignature: 422, quotes.ErrQuoteAnswered: 422, quotes.ErrQuoteNotFound: 404} {
		w := do(t, newRouter(t, &stubs{err: err}), http.MethodPost, "/api/v1/quotes/"+quoteID+"/shop-signature", `{"name":"x","signature":"y"}`, true)
		assert.Equal(t, want, w.Code, err.Error())
		assert.Contains(t, w.Body.String(), err.(interface{ Code() string }).Code())
	}
}

func TestSendQuote_online(t *testing.T) {
	s := &stubs{}

	w := do(t, newRouter(t, s), http.MethodPost, "/api/v1/quotes/"+quoteID+"/send",
		`{"method":"email","recipients":["jan@example.com"],"subject":"Offerte","online":true}`, true)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.True(t, s.gotSend.Online)
	assert.Contains(t, w.Body.String(), `"online":true`)

	w = do(t, newRouter(t, &stubs{err: quotes.ErrSigningOff}), http.MethodPost, "/api/v1/quotes/"+quoteID+"/send", `{"method":"email","online":true}`, true)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	w = do(t, newRouter(t, &stubs{err: docsend.ErrOnlineByEmail}), http.MethodPost, "/api/v1/quotes/"+quoteID+"/send", `{"method":"manual","online":true}`, true)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestQuoteEmail_online(t *testing.T) {
	s := &stubs{}

	w := do(t, newRouter(t, s), http.MethodGet, "/api/v1/quotes/"+quoteID+"/email?online=true", "", true)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.True(t, s.gotOnline)
	assert.Contains(t, w.Body.String(), `"body":"Zie {link}"`)
	assert.Contains(t, w.Body.String(), `"template_key":"quote_online"`, "#409: where the shop edits it")
}

func TestListQuotes_byStatus(t *testing.T) {
	s := &stubs{listOut: &appquotes.ListQuotesResult{}}

	w := do(t, newRouter(t, s), http.MethodGet, "/api/v1/quotes?status=accepted", "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, s.gotList.Status)
	assert.Equal(t, quotes.StatusAccepted, *s.gotList.Status)

	w = do(t, newRouter(t, s), http.MethodGet, "/api/v1/quotes?status=signed", "", true)
	assert.Equal(t, http.StatusBadRequest, w.Code, "the contract knows the statuses")
}

func TestPreviewQuoteOnline(t *testing.T) {
	s := &stubs{}

	w := do(t, newRouter(t, s), http.MethodGet, "/api/v1/quotes/"+quoteID+"/online-view", "", true)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"number":"Q-0007"`)
	assert.Contains(t, w.Body.String(), `"answerable":true`)

	w = do(t, newRouter(t, &stubs{err: quotes.ErrQuoteIsDraft}), http.MethodGet, "/api/v1/quotes/"+quoteID+"/online-view", "", true)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}
