// Package workflows holds the OpenAPI spec (source of truth) for a shop's
// invoice workflows. JWT-protected, mounted under /api/v1. Run
// `go generate ./...` after editing openapi.yaml -- never hand-edit
// workflows.gen.go.
package workflows

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
