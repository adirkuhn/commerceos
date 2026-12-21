// Package emailin holds the use cases of a shop's mailbox for incoming
// documents: setting it up (owners and admins), trying it, and reading
// its unread mail every few minutes into draft incoming documents.
package emailin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Service sets up and tries a shop's mailbox.
type Service struct {
	db        *gorm.DB
	mailboxes emailin.Repository
	dialer    emailin.Dialer
	secret    string
	outbox    eventrecord.Enqueuer
	now       func() time.Time
	// senders and skipped are the ignore list and the skipped mails (see
	// WithSenders).
	senders emailin.SenderRepository
	skipped emailin.SkippedRepository
}

func NewService(db *gorm.DB, mailboxes emailin.Repository, dialer emailin.Dialer, secret string, outbox eventrecord.Enqueuer) *Service {
	return &Service{db: db, mailboxes: mailboxes, dialer: dialer, secret: secret, outbox: outbox, now: time.Now}
}

// WithClock sets what "now" is, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func admin(ctx context.Context) error {
	if !tenant.IsTenantAdmin(ctx) {
		return emailin.ErrForbidden
	}
	return nil
}

// Get is the shop's mailbox; emailin.ErrNotFound when none is set up.
func (s *Service) Get(ctx context.Context) (*emailin.Mailbox, error) {
	if err := admin(ctx); err != nil {
		return nil, err
	}
	var out *emailin.Mailbox
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.mailboxes.Get(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getMailbox: %w", err)
	}
	return out, nil
}

// Save sets the mailbox up or changes it; a password left out keeps the
// stored one.
func (s *Service) Save(ctx context.Context, in emailin.Input) (*emailin.Mailbox, error) {
	if err := admin(ctx); err != nil {
		return nil, err
	}
	in = in.Normalized()
	var out *emailin.Mailbox
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		m, err := s.mailboxes.Get(ctx)
		switch {
		case errors.Is(err, emailin.ErrNotFound):
			m = &emailin.Mailbox{TenantID: tenant.IDFromContext(ctx)}
		case err != nil:
			return err
		}
		if err := in.Validate(m.PasswordEncrypted != ""); err != nil {
			return err
		}
		encrypted := ""
		if in.Password != nil {
			if encrypted, err = crypto.Encrypt(s.secret, *in.Password); err != nil {
				return fmt.Errorf("encrypt password: %w", err)
			}
		}
		m.Apply(in, encrypted, s.now().UTC())
		if err := s.mailboxes.Save(ctx, m); err != nil {
			return err
		}
		out = m
		return eventrecord.Record(ctx, s.outbox, events.IncomingMailboxUpdated, m.TenantID,
			eventrecord.Data{"enabled": m.Enabled, "security": string(m.Security)})
	})
	if err != nil {
		return nil, fmt.Errorf("saveMailbox: %w", err)
	}
	return out, nil
}

// Delete removes the mailbox; mail already read stays.
func (s *Service) Delete(ctx context.Context) error {
	if err := admin(ctx); err != nil {
		return err
	}
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		if err := s.mailboxes.Delete(ctx); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.IncomingMailboxDeleted, tenant.IDFromContext(ctx), eventrecord.Data{})
	})
	if err != nil {
		return fmt.Errorf("deleteMailbox: %w", err)
	}
	return nil
}

// Test connects with the settings given -- the stored password when none
// is -- logs in and opens the folder, without reading or changing mail.
func (s *Service) Test(ctx context.Context, in emailin.Input) error {
	if err := admin(ctx); err != nil {
		return err
	}
	in = in.Normalized()
	password := ""
	if in.Password != nil {
		password = *in.Password
	} else {
		err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
			m, err := s.mailboxes.Get(ctx)
			if errors.Is(err, emailin.ErrNotFound) {
				return emailin.ErrPasswordRequired
			}
			if err != nil {
				return err
			}
			if password, err = crypto.Decrypt(s.secret, m.PasswordEncrypted); err != nil {
				return emailin.ErrPasswordUnusable
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("testMailbox: %w", err)
		}
		in.Password = &password
	}
	if err := in.Validate(true); err != nil {
		return err
	}
	box, err := s.dialer.Dial(ctx, connection(in.Host, in.Port, in.Security, in.Username, password, in.Folder))
	if err != nil {
		return fmt.Errorf("testMailbox: %w", err)
	}
	_ = box.Close()
	return nil
}

func connection(host string, port int, sec emailin.Security, user, password, folder string) emailin.Connection {
	return emailin.Connection{Host: host, Port: port, Security: sec, Username: user, Password: password, Folder: folder}
}
