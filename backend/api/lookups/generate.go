// Package lookups holds the OpenAPI spec (source of truth) for a shop's
// company lookups (VIES, KVK). JWT-protected, mounted under /api/v1. Run
// `go generate ./...` after editing openapi.yaml -- never hand-edit
// lookups.gen.go.
package lookups

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
