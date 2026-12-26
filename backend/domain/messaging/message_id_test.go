package messaging_test

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/messaging"
)

var messageIDShape = regexp.MustCompile(`^<[0-9a-f]{32}@[a-z0-9.-]+>$`)

func TestNewMessageID_onTheSendersDomain(t *testing.T) {
	id := messaging.NewMessageID("Shop <hello@Shop.Example.com>")
	assert.Regexp(t, messageIDShape, id)
	assert.Contains(t, id, "@shop.example.com>")
}

func TestNewMessageID_isNewEachTime(t *testing.T) {
	assert.NotEqual(t, messaging.NewMessageID("a@example.com"), messaging.NewMessageID("a@example.com"))
}

func TestNewMessageID_withoutAUsableAddress(t *testing.T) {
	for _, from := range []string{"", "not an address", "a@", "a@bad domain"} {
		id := messaging.NewMessageID(from)
		assert.Regexp(t, messageIDShape, id, from)
		assert.Contains(t, id, "@"+messaging.FallbackMessageIDDomain+">", from)
	}
}

func TestWithMessageID_takesTheAddressTheEmailGoesOutFrom(t *testing.T) {
	msg := messaging.WithMessageID("shop@example.com", messaging.Message{FromAddress: "outlet@example.com"})
	assert.Contains(t, msg.MessageID, "@example.com>")
	other := messaging.WithMessageID("shop@example.com", messaging.Message{FromAddress: "outlet@example.org"})
	assert.Contains(t, other.MessageID, "@example.com>", "another domain goes out from the connection's address")
}

func TestWithMessageID_keepsOneGiven(t *testing.T) {
	msg := messaging.WithMessageID("shop@example.com", messaging.Message{MessageID: "<given@example.com>"})
	assert.Equal(t, "<given@example.com>", msg.MessageID)
}

func TestFromAddress(t *testing.T) {
	assert.Equal(t, "shop@example.com", messaging.FromAddress("Shop <shop@example.com>", messaging.Message{}))
	assert.Equal(t, "outlet@example.com", messaging.FromAddress("shop@example.com", messaging.Message{FromAddress: "outlet@example.com"}))
	assert.Equal(t, "", messaging.FromAddress("", messaging.Message{}))
}

func TestNormalMessageID(t *testing.T) {
	assert.Equal(t, "<abc@example.com>", messaging.NormalMessageID("  <abc@example.com> "))
	assert.Equal(t, "<abc@example.com>", messaging.NormalMessageID("abc@example.com"))
	assert.Equal(t, "<abc@example.com>", messaging.NormalMessageID("<abc@example.com> (comment)"))
	assert.Equal(t, "", messaging.NormalMessageID("   "))
	assert.Equal(t, "", messaging.NormalMessageID("<>"))
}

type addressed struct {
	from string
	err  error
}

func (addressed) Send(context.Context, messaging.Message) error { return nil }
func (a addressed) SenderAddress(context.Context) (string, error) {
	return a.from, a.err
}

type plain struct{}

func (plain) Send(context.Context, messaging.Message) error { return nil }

func TestSenderAddressOf(t *testing.T) {
	from, err := messaging.SenderAddressOf(context.Background(), addressed{from: "shop@example.com"})
	assert.NoError(t, err)
	assert.Equal(t, "shop@example.com", from)

	_, err = messaging.SenderAddressOf(context.Background(), addressed{err: errors.New("down")})
	assert.Error(t, err)

	from, err = messaging.SenderAddressOf(context.Background(), plain{})
	assert.NoError(t, err)
	assert.Empty(t, from, "a client that cannot say has no address")
}
