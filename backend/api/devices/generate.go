// Package devices holds the OpenAPI spec (source of truth) for phones
// signed in with the CommerceOS app, behind the JWT: the /mobile-login
// page's authorization, and listing and revoking phones. Every signed-in
// role may connect, list and revoke its own phones (staff in
// route_access.go); owners and admins see and revoke the shop's. The
// public token and session calls are in api/mobileauth. Run
// `go generate ./...` after editing openapi.yaml.
package devices

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
