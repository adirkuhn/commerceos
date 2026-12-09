// Package senders holds the OpenAPI spec (source of truth) for a shop's
// sender identities. JWT-protected, mounted under /api/v1. Run
// `go generate ./...` after editing openapi.yaml -- never hand-edit
// senders.gen.go.
package senders

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
