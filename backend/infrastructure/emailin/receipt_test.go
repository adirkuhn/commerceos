package emailin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/emailin"
)

// The fixtures in testdata/receipts are made up, shaped like the receipts
// common mail apps send.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "receipts", name))
	require.NoError(t, err)
	return b
}

func TestParseReceipt_displayed(t *testing.T) {
	for name, raw := range map[string][]byte{
		"LF":   fixture(t, "displayed.eml"),
		"CRLF": []byte(strings.ReplaceAll(string(fixture(t, "displayed.eml")), "\n", "\r\n")),
	} {
		r, ok, err := ParseReceipt(raw)
		require.NoError(t, err, name)
		require.True(t, ok, name)
		assert.Equal(t, "<0f3c9a1b2c3d4e5f60718293a4b5c6d7@shop.example.com>", r.OriginalMessageID, name)
		assert.Equal(t, "displayed", r.Disposition, name)
		assert.True(t, r.Displayed(), name)
		assert.Equal(t, "anna@example.com", r.FinalRecipient, name)
		assert.Empty(t, r.OriginalRecipient, name)
		assert.Equal(t, time.Date(2026, 12, 20, 9, 15, 0, 0, time.UTC), r.Date, name)
	}
}

func TestParseReceipt_deletedIsNotRead(t *testing.T) {
	r, ok, err := ParseReceipt(fixture(t, "deleted.eml"))
	require.NoError(t, err)
	require.True(t, ok, "report-type quoted, after the boundary")
	assert.Equal(t, "deleted", r.Disposition)
	assert.False(t, r.Displayed())
	assert.Equal(t, "<a1b2c3@shop.example.com>", r.OriginalMessageID)
	assert.Equal(t, "bo@example.org", r.OriginalRecipient)
}

func TestParseReceipt_forwardedAndBase64(t *testing.T) {
	r, ok, err := ParseReceipt(fixture(t, "forwarded_base64.eml"))
	require.NoError(t, err)
	require.True(t, ok, "report type in another case, the notification base64 encoded, a nested part before it")
	assert.Equal(t, "<q7@shop.example.com>", r.OriginalMessageID)
	assert.True(t, r.Displayed(), "Displayed in another case")
	assert.Equal(t, "carla@example.com", r.OriginalRecipient, "the address it was sent to")
	assert.Equal(t, "Carla@mail.example.net", r.FinalRecipient, "the mailbox it reached")
	assert.True(t, r.IsFrom("carla@example.com"))
	assert.False(t, r.IsFrom("anna@example.com"), "with several recipients, only the one it is from")
	assert.True(t, r.Date.IsZero(), "no Date header")
}

func TestParseReceipt_unreadableReceipts(t *testing.T) {
	for _, name := range []string{"malformed.eml", "no_disposition.eml"} {
		_, ok, err := ParseReceipt(fixture(t, name))
		assert.True(t, ok, "%s is a receipt", name)
		assert.ErrorIs(t, err, emailin.ErrMailUnreadable, name)
	}
	_, ok, err := ParseReceipt([]byte("Content-Type: multipart/report; report-type=disposition-notification\r\n\r\nno boundary"))
	assert.True(t, ok)
	assert.ErrorIs(t, err, emailin.ErrMailUnreadable)
}

func TestParseReceipt_otherMailsAreNoReceipts(t *testing.T) {
	for name, raw := range map[string][]byte{
		"delivery status report": fixture(t, "delivery_status.eml"),
		"a bill":                 []byte("From: billing@supplier.example.com\r\nSubject: Invoice 42\r\nContent-Type: text/plain\r\n\r\nPlease pay."),
		"no headers":             []byte("not a mail at all"),
		"bad content type":       []byte("Content-Type: ;;;\r\n\r\nx"),
	} {
		_, ok, err := ParseReceipt(raw)
		assert.NoError(t, err, name)
		assert.False(t, ok, name)
	}
}

func TestDispositionType(t *testing.T) {
	assert.Equal(t, "displayed", dispositionType("manual-action/MDN-sent-manually; displayed"))
	assert.Equal(t, "displayed", dispositionType("automatic-action/MDN-sent-automatically;displayed/error"))
	assert.Equal(t, "deleted", dispositionType(" manual-action/MDN-sent-manually ; Deleted (comment)"))
	assert.Empty(t, dispositionType("displayed"))
}

func TestRecipientAddress(t *testing.T) {
	assert.Equal(t, "anna@example.com", recipientAddress("rfc822;anna@example.com"))
	assert.Equal(t, "anna@example.com", recipientAddress("RFC822; <anna@example.com>"))
	assert.Empty(t, recipientAddress("x400; something"))
	assert.Empty(t, recipientAddress("rfc822; not an address"))
	assert.Empty(t, recipientAddress(""))
}
