package apikeys

import (
	"github.com/adirkuhn/commerceos/domain/errs"
)

// ErrNotFound covers both "no key with this ID" (Revoke) and "no active
// key with this hash" (FindActiveTenantIDByHash) -- a revoked key resolves
// the same as a never-existing one, on purpose: a caller must never learn
// which reason it failed for.
var ErrNotFound = errs.New("API_KEY_NOT_FOUND", "api key not found")

var ErrNameRequired = errs.New("API_KEY_NAME_REQUIRED", "name is required")

// ErrInvalidKind: a key is a storefront or a server key.
var ErrInvalidKind = errs.New("API_KEY_INVALID_KIND", "a key is a storefront or a server key")

// ErrServerKeyRequired: the route is for a shop's own server; a storefront
// key, which may sit in a browser, is refused (#344).
var ErrServerKeyRequired = errs.New("API_KEY_SERVER_ONLY", "this route takes a server API key, not a storefront key")
