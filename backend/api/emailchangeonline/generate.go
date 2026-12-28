// Package emailchangeonline holds the OpenAPI spec (source of truth) for
// the page where a customer confirms a new email address (#344). Public
// and unauthenticated -- the link's token is the only credential --
// mounted under /api/v1 without the JWT and rate limited per IP. Run `go
// generate ./...` after editing openapi.yaml -- never hand-edit the .gen.go.
package emailchangeonline

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
