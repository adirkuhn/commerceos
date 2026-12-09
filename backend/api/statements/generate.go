// Package statements holds the OpenAPI spec (source of truth) for the
// admin bookkeeping reports API: the balance sheet, the profit and loss
// account, the ageing of debtors and creditors and the XAF audit file
// (see domain/statements, domain/auditfile). JWT-protected, mounted
// under /api/v1 behind the Financial module. Run `go generate ./...`
// after editing openapi.yaml to regenerate statements.gen.go -- never
// hand-edit it.
package statements

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
