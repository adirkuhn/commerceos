package mbimporttargets_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/infrastructure/mbimporttargets"
)

const pdf = "%PDF-1.4\n%%EOF"

func mail(parts ...string) []byte {
	var b strings.Builder
	b.WriteString("From: Jan Voorbeeld <jan@example.com>\r\nTo: inbox@example.com\r\nSubject: Factuur\r\nMIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: multipart/mixed; boundary=XX\r\n\r\n--XX\r\nContent-Type: text/plain\r\n\r\nZie bijlage.\r\n")
	for _, p := range parts {
		b.WriteString("--XX\r\n" + p + "\r\n")
	}
	b.WriteString("--XX--\r\n")
	return []byte(b.String())
}

func TestUnpack_keepsAFileLikeAnUpload(t *testing.T) {
	var tg *mbimporttargets.Targets
	files, kind, err := tg.Unpack("inv.pdf", "application/pdf", []byte(pdf))
	require.NoError(t, err)
	assert.Equal(t, "application/pdf", kind)
	require.Len(t, files, 1)
	assert.Equal(t, "inv.pdf", files[0].Name)

	_, kind, err = tg.Unpack("logo.gif", "image/gif", []byte("GIF89a\x01\x00\x01\x00"))
	assert.ErrorIs(t, err, incoming.ErrFileType)
	assert.Equal(t, "image/gif", kind, "the kind is named in the problem")
}

func TestUnpack_takesTheDocumentsOutOfAMail(t *testing.T) {
	var tg *mbimporttargets.Targets
	raw := mail("Content-Type: application/pdf\r\nContent-Disposition: attachment; filename=\"factuur.pdf\"\r\n\r\n" + pdf)
	for _, name := range []string{"mail.eml", "MAIL.EML"} {
		files, kind, err := tg.Unpack(name, "", raw)
		require.NoError(t, err, name)
		assert.Equal(t, "message/rfc822", kind)
		require.Len(t, files, 1)
		assert.Equal(t, "factuur.pdf", files[0].Name)
		assert.Equal(t, pdf, string(files[0].Data))
	}
	// Known as a mail by Moneybird's content type too.
	files, _, err := tg.Unpack("bericht", "message/rfc822", raw)
	require.NoError(t, err)
	assert.Len(t, files, 1)

	files, _, err = tg.Unpack("mail.eml", "message/rfc822", mail())
	require.NoError(t, err, "a mail with no documents is nothing to keep, not a problem")
	assert.Empty(t, files)
}
