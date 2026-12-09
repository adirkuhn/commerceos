// Package emailin holds the OpenAPI spec (source of truth) for the admin
// API of the shop's mailbox for incoming documents (see domain/emailin).
// JWT-protected, mounted under /api/v1 behind the Financial module. Run
// `go generate ./...` after editing openapi.yaml to regenerate
// emailin.gen.go -- never hand-edit it.
package emailin

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
