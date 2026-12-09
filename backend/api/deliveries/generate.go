// Package deliveries holds the OpenAPI spec (source of truth) for the
// shop's own deliveries: which shipping methods it delivers itself, the
// deliveries booked for a day, and paying the drivers. JWT-protected,
// mounted under /api/v1. Run `go generate ./...` after editing
// openapi.yaml -- never hand-edit deliveries.gen.go.
package deliveries

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
