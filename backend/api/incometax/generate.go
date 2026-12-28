// Package incometax holds the OpenAPI spec (source of truth) for the
// owners' income-tax page: what each partner of a VOF or eenmanszaak
// copies into their income-tax return for a financial year (see
// domain/incometax, application/incometax). JWT-protected, owners and
// admins only, mounted under /api/v1 behind the Financial module. Run
// `go generate ./...` after editing openapi.yaml to regenerate
// incometax.gen.go -- never hand-edit it.
package incometax

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
