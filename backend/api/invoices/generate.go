// Package invoices holds the OpenAPI spec (source of truth) for the admin
// sales invoices API (see domain/invoices). JWT-protected, mounted under
// /api/v1 behind the Invoices module. Run `go generate ./...` after
// editing openapi.yaml to regenerate invoices.gen.go -- never hand-edit it.
package invoices

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
