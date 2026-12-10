// Package shippingsetup holds the OpenAPI spec (source of truth) for the
// Shipping module's setup: the carriers a shop ships with (built-in and
// its own), its providers (shipping connections and the internal one)
// and which carrier and providers each shop shipping method uses. Own
// spec, separate from api/shipping, so the whole module can be gated
// (404 MODULE_OFF) without touching label creation. Run `go generate
// ./api/shippingsetup/` after editing openapi.yaml.
package shippingsetup

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
