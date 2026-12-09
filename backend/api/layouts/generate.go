// Package layouts holds the OpenAPI spec (source of truth) for a shop's
// document layouts. JWT-protected, mounted under /api/v1. Run
// `go generate ./...` after editing openapi.yaml -- never hand-edit
// layouts.gen.go.
package layouts

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
