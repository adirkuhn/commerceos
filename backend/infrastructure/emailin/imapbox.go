package emailin

import (
	"github.com/adirkuhn/commerceos/internal/netguard"

	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/adirkuhn/commerceos/domain/emailin"
)

// sessionTimeout bounds a whole session with the mail server.
const sessionTimeout = 2 * time.Minute

// IMAP opens mailboxes over IMAP.
type IMAP struct {
	// TLSConfig, when set, replaces the default (tests trust their own
	// server with it).
	TLSConfig *tls.Config
	// Outbound decides which addresses the tenant's mail server may be on
	// (nil: netguard.Default). Never the internal network by default.
	Outbound *netguard.Policy
}

var _ emailin.Dialer = IMAP{}

type box struct {
	client  *imapclient.Client
	folders map[string]bool
}

// Dial connects, logs in and opens the folder.
func (d IMAP) Dial(ctx context.Context, c emailin.Connection) (emailin.Box, error) {
	address := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	outbound := d.Outbound
	if outbound == nil {
		outbound = netguard.Default()
	}
	conn, err := outbound.Dialer(15*time.Second).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", emailin.ErrConnectFailed, err)
	}
	_ = conn.SetDeadline(time.Now().Add(sessionTimeout))
	cfg := d.TLSConfig
	if cfg == nil {
		cfg = &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	}
	var client *imapclient.Client
	switch c.Security {
	case emailin.SecurityTLS:
		tc := tls.Client(conn, cfg)
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("%w: %v", emailin.ErrConnectFailed, err)
		}
		client = imapclient.New(tc, nil)
	case emailin.SecurityStartTLS:
		client, err = imapclient.NewStartTLS(conn, &imapclient.Options{TLSConfig: cfg})
		if err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("%w: start TLS: %v", emailin.ErrConnectFailed, err)
		}
	default:
		client = imapclient.New(conn, nil)
	}
	if err := client.WaitGreeting(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("%w: %v", emailin.ErrConnectFailed, err)
	}
	if err := client.Login(c.Username, c.Password).Wait(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("%w: %v", emailin.ErrLoginFailed, err)
	}
	b := &box{client: client, folders: map[string]bool{}}
	if _, err := client.Select(c.Folder, nil).Wait(); err != nil {
		_ = b.Close()
		return nil, fmt.Errorf("%w: %q: %v", emailin.ErrFolderMissing, c.Folder, err)
	}
	return b, nil
}

func (b *box) Unread(_ context.Context, max int) ([]emailin.Envelope, error) {
	found, err := b.client.UIDSearch(&imap.SearchCriteria{NotFlag: []imap.Flag{imap.FlagSeen}}, nil).Wait()
	if err != nil {
		return nil, err
	}
	uids := found.AllUIDs()
	slices.Sort(uids)
	if len(uids) > max {
		uids = uids[:max]
	}
	if len(uids) == 0 {
		return nil, nil
	}
	msgs, err := b.client.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, RFC822Size: true}).Collect()
	if err != nil {
		return nil, err
	}
	out := make([]emailin.Envelope, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, emailin.Envelope{UID: uint32(m.UID), Size: m.RFC822Size})
	}
	slices.SortFunc(out, func(a, b emailin.Envelope) int { return int(a.UID) - int(b.UID) })
	return out, nil
}

// Fetch leaves the mail unread.
func (b *box) Fetch(_ context.Context, uid uint32) ([]byte, error) {
	section := &imap.FetchItemBodySection{Peek: true}
	msgs, err := b.client.Fetch(imap.UIDSetNum(imap.UID(uid)), &imap.FetchOptions{BodySection: []*imap.FetchItemBodySection{section}}).Collect()
	if err != nil {
		return nil, err
	}
	if len(msgs) == 0 {
		return nil, errors.New("the mail is gone")
	}
	return msgs[0].FindBodySection(section), nil
}

func (b *box) Done(_ context.Context, uid uint32, folder string) error {
	set := imap.UIDSetNum(imap.UID(uid))
	seen := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}
	if err := b.client.Store(set, seen, nil).Close(); err != nil {
		return fmt.Errorf("mark read: %w", err)
	}
	if folder == "" {
		return nil
	}
	if err := b.ensure(folder); err != nil {
		return err
	}
	if _, err := b.client.Move(set, folder).Wait(); err != nil {
		return fmt.Errorf("move to %s: %w", folder, err)
	}
	return nil
}

// ensure makes the folder when the server does not have it yet.
func (b *box) ensure(folder string) error {
	if b.folders[folder] {
		return nil
	}
	found, err := b.client.List("", folder, nil).Collect()
	if err != nil {
		return fmt.Errorf("look for folder %s: %w", folder, err)
	}
	if len(found) == 0 {
		if err := b.client.Create(folder, nil).Wait(); err != nil {
			return fmt.Errorf("make folder %s: %w", folder, err)
		}
	}
	b.folders[folder] = true
	return nil
}

func (b *box) Close() error {
	_ = b.client.Logout().Wait()
	return b.client.Close()
}
