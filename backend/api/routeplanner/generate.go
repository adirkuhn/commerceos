// Package routeplanner holds the OpenAPI spec (source of truth) for
// connecting the shop's route planner (OpenRouteService) on the
// Integrations page. A small module of its own, like api/emailintegration:
// listing and disconnecting reuse api/integrations' generic
// GET /integrations/connections and DELETE /integrations/connections/{id}.
// Run `go generate ./...` after editing openapi.yaml -- never hand-edit
// routeplanner.gen.go.
package routeplanner

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
