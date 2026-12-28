// Package suspense holds the OpenAPI spec (source of truth) for the "To
// classify" API: what waits on the suspense account, the payments that
// wait for their bank transaction, and booking one on another account
// (see domain/suspense, application/suspense). JWT-protected, mounted
// under /api/v1 behind the Financial module. Run `go generate ./...`
// after editing openapi.yaml to regenerate suspense.gen.go -- never
// hand-edit it.
package suspense

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
