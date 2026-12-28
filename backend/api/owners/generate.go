// Package owners holds the OpenAPI spec (source of truth) for who owns
// the business: its legal form, a partnership's partners and each
// financial year's profit split (see domain/owners, application/owners).
// JWT-protected, mounted under /api/v1 behind the Financial module. Run
// `go generate ./...` after editing openapi.yaml to regenerate
// owners.gen.go -- never hand-edit it.
package owners

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
