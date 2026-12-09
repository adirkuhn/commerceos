// Package mbimport holds the OpenAPI spec (source of truth) for the admin
// Moneybird import API (see domain/mbimport, application/mbimport).
// JWT-protected, mounted under /api/v1. Run `go generate ./...` after
// editing openapi.yaml to regenerate mbimport.gen.go -- never hand-edit it.
package mbimport

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
