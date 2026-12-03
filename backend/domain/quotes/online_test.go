package quotes_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/quotes"
)

// drawn is a small PNG with a stroke on it.
func drawn(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 60, 20))
	for x := 5; x < 55; x++ {
		img.Set(x, 10, color.Black)
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func blankPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 60, 20))))
	return buf.Bytes()
}

func customerSig(t *testing.T) quotes.Signature {
	return quotes.Signature{Name: " Jan Voorbeeld ", Email: "jan@example.com", Image: drawn(t), IP: "192.0.2.1", UserAgent: "test", SignedAt: now}
}

func TestNewLink_OpensUntilItExpires(t *testing.T) {
	var o quotes.Online
	token, err := o.NewLink(now, 30)
	require.NoError(t, err)

	assert.NotEmpty(t, token)
	assert.NotContains(t, string(o.TokenHash), token, "only a hash is kept")
	assert.True(t, o.Opens(token, now.Add(29*24*time.Hour)))
	assert.False(t, o.Opens(token, now.Add(30*24*time.Hour)), "expired")
	assert.False(t, o.Opens(token+"x", now))
	assert.False(t, quotes.Online{}.Opens(token, now), "no link yet")
}

func TestNewLink_ReplacesTheEarlierOne(t *testing.T) {
	var o quotes.Online
	first, _ := o.NewLink(now, 30)
	second, err := o.NewLink(now, 30)
	require.NoError(t, err)

	assert.NotEqual(t, first, second)
	assert.False(t, o.Opens(first, now))
	assert.True(t, o.Opens(second, now))
}

func TestAccept(t *testing.T) {
	var o quotes.Online
	require.NoError(t, o.Accept(customerSig(t)))

	assert.Equal(t, quotes.Accepted, o.Answer)
	assert.Equal(t, "Jan Voorbeeld", o.Customer.Name)
	assert.Equal(t, now, *o.AnsweredAt)
	assert.ErrorIs(t, o.Accept(customerSig(t)), quotes.ErrQuoteAnswered, "answered once")
	assert.ErrorIs(t, o.Reject("", now), quotes.ErrQuoteAnswered)
	_, err := o.NewLink(now, 30)
	assert.ErrorIs(t, err, quotes.ErrQuoteAnswered)
	assert.ErrorIs(t, o.SignAsShop(customerSig(t)), quotes.ErrQuoteAnswered)
}

func TestAccept_Refused(t *testing.T) {
	cases := map[string]struct {
		change func(*quotes.Signature)
		want   error
	}{
		"no name":    {func(s *quotes.Signature) { s.Name = " " }, quotes.ErrSignerName},
		"long name":  {func(s *quotes.Signature) { s.Name = strings.Repeat("x", 121) }, quotes.ErrSignerName},
		"no email":   {func(s *quotes.Signature) { s.Email = "" }, quotes.ErrSignerEmail},
		"bad email":  {func(s *quotes.Signature) { s.Email = "Jan <jan@example.com>" }, quotes.ErrSignerEmail},
		"no drawing": {func(s *quotes.Signature) { s.Image = nil }, quotes.ErrSignature},
		"blank":      {func(s *quotes.Signature) { s.Image = blankPNG(t) }, quotes.ErrSignature},
		"not a png":  {func(s *quotes.Signature) { s.Image = []byte("GIF89a") }, quotes.ErrSignature},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var o quotes.Online
			sig := customerSig(t)
			tc.change(&sig)
			assert.ErrorIs(t, o.Accept(sig), tc.want)
			assert.False(t, o.Answered())
		})
	}
}

func TestReject(t *testing.T) {
	var o quotes.Online
	require.NoError(t, o.Reject("  Too expensive  ", now))
	assert.Equal(t, quotes.Rejected, o.Answer)
	assert.Equal(t, "Too expensive", o.RejectReason)
	assert.Nil(t, o.Signatures())

	var long quotes.Online
	assert.ErrorIs(t, long.Reject(strings.Repeat("x", 2001), now), quotes.ErrRejectReason)
}

func TestSignatures_ShopShownOnlyOnceAccepted(t *testing.T) {
	var o quotes.Online
	shop := quotes.Signature{Name: "Example Shop B.V.", Image: drawn(t), SignedAt: now, SignedBy: "user-1"}
	require.NoError(t, o.SignAsShop(shop), "the shop needs no email")
	assert.Nil(t, o.Signatures(), "not before the customer signed")

	require.NoError(t, o.Accept(customerSig(t)))
	sigs := o.Signatures()
	require.Len(t, sigs, 2)
	assert.Equal(t, "Example Shop B.V.", sigs[0].Name)
	assert.Equal(t, "Jan Voorbeeld", sigs[1].Name)
}

func TestDecodeSignatureDataURL(t *testing.T) {
	img := drawn(t)
	got, err := quotes.DecodeSignatureDataURL("data:image/png;base64," + base64.StdEncoding.EncodeToString(img))
	require.NoError(t, err)
	assert.Equal(t, img, got)

	for _, bad := range []string{"", "data:image/jpeg;base64,AAAA", "data:image/png;base64,!!", "data:image/png;base64," + base64.StdEncoding.EncodeToString(blankPNG(t))} {
		_, err := quotes.DecodeSignatureDataURL(bad)
		assert.ErrorIs(t, err, quotes.ErrSignature, bad)
	}
}

func TestStatusOf(t *testing.T) {
	yesterday := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC)
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	cases := []struct {
		name   string
		number int64
		sent   *time.Time
		valid  *time.Time
		answer quotes.Answer
		link   *time.Time
		want   quotes.Status
	}{
		{"draft", 0, nil, nil, "", nil, quotes.StatusDraft},
		{"final", 7, nil, nil, "", nil, quotes.StatusFinal},
		{"final, valid through today", 7, nil, &today, "", nil, quotes.StatusFinal},
		{"sent", 7, &past, nil, "", &future, quotes.StatusSent},
		{"offer ran out", 7, &past, &yesterday, "", nil, quotes.StatusExpired},
		{"link ran out", 7, &past, nil, "", &past, quotes.StatusExpired},
		{"accepted beats expiry", 7, &past, &yesterday, quotes.Accepted, &past, quotes.StatusAccepted},
		{"rejected", 7, &past, nil, quotes.Rejected, nil, quotes.StatusRejected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, quotes.StatusOf(tc.number, tc.sent, tc.valid, tc.answer, tc.link, now))
		})
	}
	assert.True(t, quotes.ValidStatus("accepted"))
	assert.False(t, quotes.ValidStatus("signed"))
}

func TestRevise_RefusedOnceAnswered(t *testing.T) {
	q, err := quotes.NewQuote("t1", quotes.Input{CurrencyCode: "EUR", Lines: []quotes.Line{line("A", 1, 100)}}, "u", now)
	require.NoError(t, err)
	q.Number, q.Answer = 3, quotes.Accepted

	assert.ErrorIs(t, q.Revise(quotes.Input{CurrencyCode: "EUR"}, now), quotes.ErrQuoteAnswered)
	assert.Len(t, q.Lines, 1)
}
