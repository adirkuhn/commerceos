// Package ledger holds the OpenAPI spec (source of truth) for the admin
// chart of accounts API (see domain/ledger). JWT-protected, mounted under
// /api/v1, behind the Financial module. Run `go generate ./...` after
// editing openapi.yaml to regenerate ledger.gen.go -- never hand-edit it.
package ledger

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
