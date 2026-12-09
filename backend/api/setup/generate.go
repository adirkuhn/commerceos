// Package setup holds the OpenAPI spec (source of truth) for a shop's
// first-run set-up checklist. JWT-protected, mounted under /api/v1. Run
// `go generate ./...` after editing openapi.yaml -- never hand-edit
// setup.gen.go.
package setup

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
