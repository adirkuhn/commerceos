// Package incoming holds the OpenAPI spec (source of truth) for the admin
// incoming documents API (see domain/incoming). JWT-protected, mounted
// under /api/v1 behind the Financial module. Run `go generate ./...` after
// editing openapi.yaml to regenerate incoming.gen.go -- never hand-edit it.
package incoming

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
