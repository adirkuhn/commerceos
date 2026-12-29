// Package smtp implements domain/messaging.Client over stdlib net/smtp --
// points at any SMTP relay (Gmail/Workspace, Mailgun/SES's SMTP endpoint,
// a self-hosted Postfix, etc.) via plain config, no vendor SDK required.
// A future REST-API provider (Resend, SendGrid...) would live alongside
// this as its own domain/messaging.Client implementation, selected the
// same way infrastructure/myparcel/infrastructure/stripe's own factories
// are.
package smtp

import (
	"github.com/adirkuhn/commerceos/internal/netguard"

	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/smtp"

	"github.com/adirkuhn/commerceos/domain/messaging"
)

// Config is intentionally plain fields, not a struct tag/env-loader magic
// (see this repo's config-loading convention) -- internal/config populates
// it from SMTP_HOST/SMTP_PORT/SMTP_USERNAME/SMTP_PASSWORD/SMTP_FROM.
type Config struct {
	Host     string
	Port     string
	Username string
	Password string
	From     string
	// Outbound, when set, is checked against Host before every send: a
	// tenant's own mail server must not be on the internal network. The
	// platform server (SMTP_HOST, the operator's) leaves it nil.
	Outbound *netguard.Policy
}

type Client struct {
	cfg Config
}

func NewClient(cfg Config) *Client {
	return &Client{cfg: cfg}
}

var _ messaging.Client = (*Client)(nil)

// Send uses net/smtp.SendMail, which opportunistically STARTTLS's when the
// server advertises the extension (true of virtually every relay on port
// 587) -- no implicit-TLS (port 465/SMTPS) support, matching what a
// generic STARTTLS relay needs; that's an explicit gap, not silently
// assumed to work.
func (c *Client) Send(ctx context.Context, msg messaging.Message) error {
	if msg.Channel != messaging.ChannelEmail {
		return fmt.Errorf("smtp.Client.Send: unsupported channel %q", msg.Channel)
	}
	if c.cfg.Outbound != nil {
		if err := c.cfg.Outbound.CheckHost(ctx, c.cfg.Host); err != nil {
			return fmt.Errorf("smtp.Client.Send: %w", err)
		}
	}

	addr := net.JoinHostPort(c.cfg.Host, c.cfg.Port)
	var auth smtp.Auth
	if c.cfg.Username != "" {
		auth = smtp.PlainAuth("", c.cfg.Username, c.cfg.Password, c.cfg.Host)
	}

	body := buildMessage(c.cfg.From, msg, "commerceos-"+randomBoundary())

	if err := smtp.SendMail(addr, auth, c.cfg.From, []string{msg.To}, body); err != nil {
		return fmt.Errorf("smtp.Client.Send: %w", err)
	}
	return nil
}

var _ messaging.SenderAddresser = (*Client)(nil)

// SenderAddress is the address the client sends as (SMTP_FROM, or the
// shop's email connection's).
func (c *Client) SenderAddress(context.Context) (string, error) { return c.cfg.From, nil }

// ClientFactory implements domain/messaging.EmailClientFactory -- see that
// interface's doc comment for why a factory exists even though there's
// only one Client implementation.
type ClientFactory struct{}

func NewClientFactory() ClientFactory { return ClientFactory{} }

func (ClientFactory) NewClient(host, port, username, password, from string) messaging.Client {
	return NewClient(Config{Host: host, Port: port, Username: username, Password: password, From: from, Outbound: netguard.Default()})
}

func randomBoundary() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
