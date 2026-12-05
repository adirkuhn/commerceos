package messaging_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/messaging"
)

func TestSenderHeaders_noSenderKeepsConnection(t *testing.T) {
	from, replyTo := messaging.SenderHeaders("shop@example.com", messaging.Message{})
	assert.Equal(t, "shop@example.com", from)
	assert.Empty(t, replyTo)
}

func TestSenderHeaders_nameOnTheConnectionAddress(t *testing.T) {
	from, replyTo := messaging.SenderHeaders("shop@example.com", messaging.Message{FromName: "Example Shop"})
	assert.Equal(t, `"Example Shop" <shop@example.com>`, from)
	assert.Empty(t, replyTo)
}

func TestSenderHeaders_addressOnTheConnectionDomainIsUsed(t *testing.T) {
	from, replyTo := messaging.SenderHeaders("shop@example.com",
		messaging.Message{FromName: "Example Outlet", FromAddress: "outlet@Example.com", ReplyTo: "help@example.com"})
	assert.Equal(t, `"Example Outlet" <outlet@Example.com>`, from)
	assert.Equal(t, "help@example.com", replyTo)
}

func TestSenderHeaders_otherDomainBecomesReplyTo(t *testing.T) {
	from, replyTo := messaging.SenderHeaders("Shop <shop@example.com>",
		messaging.Message{FromName: "Example Outlet", FromAddress: "outlet@example.org"})
	assert.Equal(t, `"Example Outlet" <shop@example.com>`, from, "sent from the connection's own address")
	assert.Equal(t, "outlet@example.org", replyTo, "answers still reach the sender")
}

func TestSenderHeaders_explicitReplyToWins(t *testing.T) {
	_, replyTo := messaging.SenderHeaders("shop@example.com",
		messaging.Message{FromAddress: "outlet@example.org", ReplyTo: "help@example.org"})
	assert.Equal(t, "help@example.org", replyTo)
}

func TestSenderHeaders_unreadableConnectionAddressIsKept(t *testing.T) {
	from, replyTo := messaging.SenderHeaders("not an address", messaging.Message{FromName: "Example Outlet", FromAddress: "outlet@example.org"})
	assert.Equal(t, "not an address", from)
	assert.Equal(t, "outlet@example.org", replyTo)
}
