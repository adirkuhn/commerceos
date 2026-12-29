// Package channelcontacts holds the OpenAPI spec (source of truth) for the
// contact API a shop's own server calls for a signed-in customer (#344):
// read their contact choices, change how they hear about a shipment, ask
// for a new email address, confirm or stop WhatsApp. Authenticated with a
// server API key (never a storefront key, which may sit in a browser),
// mounted under /api/v1 without the JWT. Run `go generate ./...` after
// editing openapi.yaml -- never hand-edit the .gen.go.
package channelcontacts

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
