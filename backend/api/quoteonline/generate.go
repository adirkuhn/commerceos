// Package quoteonline holds the OpenAPI spec (source of truth) for the
// page where a customer answers a quote online. Public and
// unauthenticated -- the link's token is the only credential -- mounted
// under /api/v1 without the JWT and rate limited per IP. Run `go generate
// ./...` after editing openapi.yaml -- never hand-edit quoteonline.gen.go.
package quoteonline

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
