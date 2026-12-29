// Package apikeys models a tenant's storefront API keys -- what a
// connected storefront (e.g. the WooCommerce plugin) presents as a bearer
// token to call CommerceOS' authenticated public-storefront API. Several
// named, independently revocable keys per tenant, unlike the single
// anonymous rotate-only key this replaced.
package apikeys

import "time"

// APIKey never carries the plaintext key past generation time -- only
// KeyHash persists, and even that stays inside the repository layer (see
// Repository.FindActiveTenantIDByHash); application-layer callers outside
// this package only ever see ID/Name/Description/CreatedAt/RevokedAt/
// SalesChannelID.
type APIKey struct {
	ID          string
	TenantID    string
	Name        string
	Description string
	KeyHash     string
	// SalesChannelID is nil for a tenant-wide key (e.g. the WooCommerce
	// plugin's, or any key minted before this field existed). Set scopes
	// the key to one specific channels.SalesChannel -- what lets a tenant
	// run more than one internal storefront (e.g. B2C and B2B) with each
	// one's checkout key resolving to its own catalog/pricing rules. See
	// application/storefront's use cases, the only callers that read this.
	SalesChannelID *string
	// Kind says where the key may be used: a storefront key may sit in a
	// shopper's browser, a server key only on a shop's own server (#344).
	Kind      Kind
	CreatedAt time.Time
	// RevokedAt is nil for an active key.
	RevokedAt *time.Time
}

func (k APIKey) IsRevoked() bool {
	return k.RevokedAt != nil
}

// ResolvedAPIKey is what a plaintext key resolves to -- see
// Repository.FindActiveTenantIDByHash.
type ResolvedAPIKey struct {
	TenantID string
	// SalesChannelID mirrors APIKey.SalesChannelID.
	SalesChannelID *string
	// Kind mirrors APIKey.Kind.
	Kind Kind
}

// Kind is where a key may be used.
type Kind string

const (
	// KindStorefront: the storefront API; the key may be seen in a
	// shopper's browser. Every key minted before #344 is one.
	KindStorefront Kind = "storefront"
	// KindServer: a secret for a shop's own server, never a browser. Only
	// it may read or change a customer's contact details (#344).
	KindServer Kind = "server"
)

// ParseKind reads a kind; "" is a storefront key.
func ParseKind(s string) (Kind, error) {
	switch Kind(s) {
	case "", KindStorefront:
		return KindStorefront, nil
	case KindServer:
		return KindServer, nil
	}
	return "", ErrInvalidKind
}
