package quotes_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/senders"
)

func TestQuoteSetSender(t *testing.T) {
	outlet, empty := "s1", ""
	q := quotes.Quote{}
	require.NoError(t, q.SetSender(&outlet))
	assert.Equal(t, &outlet, q.SenderIdentityID)
	require.NoError(t, q.SetSender(&empty))
	assert.Nil(t, q.SenderIdentityID)

	final := quotes.Quote{Number: 7}
	assert.ErrorIs(t, final.SetSender(&outlet), senders.ErrFixed)
}

func TestQuoteFixSender(t *testing.T) {
	outlet, market := "s1", "s2"
	q := quotes.Quote{}
	q.FixSender(&market)
	assert.Equal(t, &market, q.SenderIdentityID)

	own := quotes.Quote{SenderIdentityID: &outlet}
	own.FixSender(&market)
	assert.Equal(t, &outlet, own.SenderIdentityID)

	final := quotes.Quote{Number: 7}
	final.FixSender(&market)
	assert.Nil(t, final.SenderIdentityID, "a final quote is not fixed again")
}
