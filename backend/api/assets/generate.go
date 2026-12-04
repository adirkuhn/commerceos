// Package assets holds the OpenAPI spec (source of truth) for the admin
// fixed assets API: the assets, their schedules, disposals and the fixed
// asset accounts (see domain/assets, application/assets). JWT-protected,
// mounted under /api/v1 behind the Financial module. Run `go generate
// ./...` after editing openapi.yaml to regenerate assets.gen.go -- never
// hand-edit it.
package assets

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
