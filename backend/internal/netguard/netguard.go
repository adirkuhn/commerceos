// Package netguard keeps outbound requests to addresses a tenant chose
// (a WooCommerce store, a webhook forward target, an AI provider's base
// URL, a WhatsApp API, a mail server) off the internal network: loopback,
// private and link-local ranges (Docker services, the cloud metadata
// address), carrier-grade NAT and every other address that is not public.
//
// The check runs on the address actually dialled, after DNS resolution,
// for every connection, so a hostname that resolves to an internal
// address, a DNS answer that changes between checks, and a redirect to an
// internal host are all refused alike.
//
// An operator can let named private ranges through with
// OUTBOUND_ALLOW_PRIVATE (comma separated CIDR ranges or addresses), e.g.
// a self-hosted Ollama on the LAN.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ErrBlocked: the address is not public and not in the operator's
// allow-list.
var ErrBlocked = errors.New("netguard: address not allowed for outbound requests")

// EnvAllowPrivate names the operator's allow-list variable.
const EnvAllowPrivate = "OUTBOUND_ALLOW_PRIVATE"

const (
	defaultTimeout = 30 * time.Second
	dialTimeout    = 10 * time.Second
	maxRedirects   = 5
)

// blockedRanges are not public, next to what netip's Is* methods catch.
var blockedRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),     // "this network"
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),  // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"), // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),   // reserved, broadcast
}

var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// Policy decides which addresses outbound requests may reach.
type Policy struct {
	allow []netip.Prefix
}

// NewPolicy allows public addresses and the given (private) ranges.
func NewPolicy(allow []netip.Prefix) *Policy {
	return &Policy{allow: allow}
}

// FromEnv builds the policy from OUTBOUND_ALLOW_PRIVATE.
func FromEnv() (*Policy, error) {
	allow, err := ParsePrefixes(os.Getenv(EnvAllowPrivate))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", EnvAllowPrivate, err)
	}
	return NewPolicy(allow), nil
}

var (
	defaultOnce   sync.Once
	defaultPolicy *Policy
)

// Default is the process's policy, read from the environment once. A
// malformed allow-list is logged and allows nothing private.
func Default() *Policy {
	defaultOnce.Do(func() {
		p, err := FromEnv()
		if err != nil {
			log.Printf("netguard: %v; no private address is allowed", err)
			p = NewPolicy(nil)
		}
		defaultPolicy = p
	})
	return defaultPolicy
}

// ParsePrefixes reads comma separated CIDR ranges or single addresses.
func ParsePrefixes(raw string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !strings.Contains(part, "/") {
			addr, err := netip.ParseAddr(part)
			if err != nil {
				return nil, fmt.Errorf("parse %q: %w", part, err)
			}
			out = append(out, netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(part)
		if err != nil {
			return nil, fmt.Errorf("parse %q: %w", part, err)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// Allowed reports whether outbound requests may reach addr. A nil
// Policy allows public addresses only.
func (p *Policy) Allowed(addr netip.Addr) bool {
	addr = addr.Unmap()
	var allow []netip.Prefix
	if p != nil {
		allow = p.allow
	}
	for _, r := range allow {
		if r.Contains(addr) {
			return true
		}
	}
	return public(addr)
}

func public(addr netip.Addr) bool {
	if nat64.Contains(addr) {
		b := addr.As16()
		return public(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
	}
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() ||
		addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	for _, r := range blockedRanges {
		if r.Contains(addr) {
			return false
		}
	}
	return true
}

// control runs on every dialled address, after DNS resolution.
func (p *Policy) control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrBlocked, address)
	}
	if !p.Allowed(ap.Addr()) {
		return fmt.Errorf("%w: %s", ErrBlocked, ap.Addr())
	}
	return nil
}

// Dialer dials only allowed addresses. timeout 0 means 10s.
func (p *Policy) Dialer(timeout time.Duration) *net.Dialer {
	if timeout == 0 {
		timeout = dialTimeout
	}
	return &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second, Control: p.control}
}

// Transport is http.DefaultTransport dialling through Dialer, with no
// proxy: through a proxy the check would only see the proxy's address.
func (p *Policy) Transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = p.Dialer(0).DialContext
	return t
}

// Client uses Transport and follows at most 5 redirects, each dialled
// through the same check. timeout 0 means 30s.
func (p *Policy) Client(timeout time.Duration) *http.Client {
	if timeout == 0 {
		timeout = defaultTimeout
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: p.Transport(),
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("netguard: stopped after %d redirects", maxRedirects)
			}
			return nil
		},
	}
}

// ClientNoTimeout is Client without an overall timeout, for calls bound
// by their context that may stream for long (an AI model's answer).
func (p *Policy) ClientNoTimeout() *http.Client {
	c := p.Client(0)
	c.Timeout = 0
	return c
}

// CheckHost resolves host and refuses it when any of its addresses is not
// allowed: for a client that dials on its own (net/smtp). The dial itself
// may resolve again, so prefer Dialer where the client takes one.
func (p *Policy) CheckHost(ctx context.Context, host string) error {
	if addr, err := netip.ParseAddr(host); err == nil {
		if !p.Allowed(addr) {
			return fmt.Errorf("%w: %s", ErrBlocked, addr)
		}
		return nil
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return fmt.Errorf("netguard: resolve %s: %w", host, err)
	}
	for _, addr := range addrs {
		if !p.Allowed(addr) {
			return fmt.Errorf("%w: %s resolves to %s", ErrBlocked, host, addr)
		}
	}
	return nil
}
