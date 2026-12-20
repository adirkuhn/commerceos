// Package mobileauth holds the OpenAPI spec (source of truth) for the
// CommerceOS app's public calls: its connect settings, trading the
// one-time code of /mobile-login for a device token, and trading the
// device token for a short access token. Mounted outside the JWT like
// api/scannerauth -- the app has no token yet. The token and session
// calls are rate-limited per IP. Run `go generate ./...` after editing
// openapi.yaml.
package mobileauth

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
