// Package customfields holds the OpenAPI spec (source of truth) for a
// shop's custom fields and their values. JWT-protected, mounted under
// /api/v1. Run `go generate ./...` after editing openapi.yaml -- never
// hand-edit customfields.gen.go.
package customfields

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
