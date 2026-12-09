// Package journal holds the OpenAPI spec (source of truth) for the admin
// journal API: journal entries, the opening balance, an account's lines
// and the trial balance (see domain/journal). JWT-protected, mounted under
// /api/v1 behind the Financial module. Run `go generate ./...` after
// editing openapi.yaml to regenerate journal.gen.go -- never hand-edit it.
package journal

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
