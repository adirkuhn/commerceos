package emailin

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/emailin"
)

func message(subject string) string {
	return "From: a@example.org\r\nTo: docs@example.com\r\nSubject: " + subject + "\r\n\r\nHello\r\n"
}

type literalReader struct {
	*bytes.Reader
	size int64
}

func (l literalReader) Size() int64 { return l.size }

// serve runs an in-memory IMAP server with one user and returns how to
// reach it.
func serve(t *testing.T, caps imap.CapSet, messages ...string) (emailin.Connection, *imapmemserver.User) {
	t.Helper()
	user := imapmemserver.NewUser("docs@example.com", "secret")
	require.NoError(t, user.Create("INBOX", nil))
	for _, m := range messages {
		_, err := user.Append("INBOX", literalReader{bytes.NewReader([]byte(m)), int64(len(m))}, &imap.AppendOptions{})
		require.NoError(t, err)
	}
	mem := imapmemserver.New()
	mem.AddUser(user)
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps: caps, InsecureAuth: true, Logger: log.New(io.Discard, "", 0),
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	p, _ := strconv.Atoi(port)
	return emailin.Connection{Host: host, Port: p, Security: emailin.SecurityNone, Username: "docs@example.com", Password: "secret", Folder: "INBOX"}, user
}

func count(t *testing.T, user *imapmemserver.User, folder string, unseen bool) uint32 {
	t.Helper()
	st, err := user.Status(folder, &imap.StatusOptions{NumMessages: true, NumUnseen: true})
	require.NoError(t, err)
	if unseen {
		return *st.NumUnseen
	}
	return *st.NumMessages
}

func TestIMAP_UnreadFetchAndDone(t *testing.T) {
	for name, caps := range map[string]imap.CapSet{
		"with MOVE":    {imap.CapIMAP4rev1: {}, imap.CapMove: {}},
		"without MOVE": {imap.CapIMAP4rev1: {}},
	} {
		t.Run(name, func(t *testing.T) {
			conn, user := serve(t, caps, message("first"), message("second"), message("third"))
			ctx := context.Background()
			b, err := testIMAP.Dial(ctx, conn)
			require.NoError(t, err)
			defer func() { _ = b.Close() }()

			list, err := b.Unread(ctx, 2)
			require.NoError(t, err)
			require.Len(t, list, 2)
			assert.Less(t, list[0].UID, list[1].UID)
			assert.Equal(t, int64(len(message("first"))), list[0].Size)

			raw, err := b.Fetch(ctx, list[1].UID)
			require.NoError(t, err)
			assert.Contains(t, string(raw), "Subject: second")
			assert.Equal(t, uint32(3), count(t, user, "INBOX", true), "fetching leaves it unread")

			require.NoError(t, b.Done(ctx, list[0].UID, "Processed"))
			require.NoError(t, b.Done(ctx, list[1].UID, ""))
			assert.Equal(t, uint32(2), count(t, user, "INBOX", false))
			assert.Equal(t, uint32(1), count(t, user, "INBOX", true))
			assert.Equal(t, uint32(1), count(t, user, "Processed", false))
			assert.Equal(t, uint32(0), count(t, user, "Processed", true), "moved mail is read")

			left, err := b.Unread(ctx, 10)
			require.NoError(t, err)
			require.Len(t, left, 1, "read mail is not listed again")
		})
	}
}

func TestIMAP_DialErrors(t *testing.T) {
	conn, _ := serve(t, imap.CapSet{imap.CapIMAP4rev1: {}})
	ctx := context.Background()

	wrong := conn
	wrong.Password = "wrong"
	_, err := testIMAP.Dial(ctx, wrong)
	assert.True(t, errors.Is(err, emailin.ErrLoginFailed), "%v", err)

	missing := conn
	missing.Folder = "Nope"
	_, err = testIMAP.Dial(ctx, missing)
	assert.True(t, errors.Is(err, emailin.ErrFolderMissing), "%v", err)
	assert.True(t, strings.Contains(err.Error(), "Nope"))

	closed := conn
	closed.Port = 1
	_, err = testIMAP.Dial(ctx, closed)
	assert.True(t, errors.Is(err, emailin.ErrConnectFailed), "%v", err)
}
