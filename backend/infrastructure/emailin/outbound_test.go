package emailin

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/internal/netguard"
)

// The tests' IMAP server listens on loopback: they allow loopback, as an
// operator would a mail server on a private address.
var testIMAP = IMAP{Outbound: netguard.NewPolicy([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")})}

// A tenant's mailbox is on their mail server: an internal address (a
// Docker service, the metadata address) is never dialled.
func TestIMAP_aServerOnAnInternalAddressIsRefused(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "10.0.0.5", "169.254.169.254"} {
		_, err := IMAP{Outbound: netguard.NewPolicy(nil)}.Dial(context.Background(),
			emailin.Connection{Host: host, Port: 993, Security: emailin.SecurityTLS, Username: "u", Password: "p", Folder: "INBOX"})
		assert.True(t, errors.Is(err, netguard.ErrBlocked), "%s: %v", host, err)
	}
}
