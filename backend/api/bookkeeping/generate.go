// Package bookkeeping holds the OpenAPI spec (source of truth) for the
// admin bookkeeping API: VAT codes and the chart of accounts (see
// domain/vat, domain/ledger). JWT-protected, mounted under /api/v1. Run
// `go generate ./...` after editing openapi.yaml to regenerate
// bookkeeping.gen.go -- never hand-edit that file.
package bookkeeping

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
