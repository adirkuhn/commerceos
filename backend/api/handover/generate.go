// Package handover holds the OpenAPI spec (source of truth) for handing
// packed orders over to a courier of the shop or a carrier's driver. Own
// spec, gated with the Shipping module. Run `go generate ./api/handover/`
// after editing openapi.yaml.
package handover

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
