// Package bank holds the OpenAPI spec (source of truth) for the admin
// bank API: financial accounts and their transactions (see domain/banking). JWT-protected, mounted
// under /api/v1 behind the Financial module. Run `go generate ./...` after
// editing openapi.yaml to regenerate bank.gen.go -- never hand-edit it.
package bank

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
