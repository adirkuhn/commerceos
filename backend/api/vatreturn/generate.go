// Package vatreturn holds the OpenAPI spec (source of truth) for the admin
// VAT return API: the Dutch VAT return per VAT period, its corrections,
// the EU sales listing (ICP) and the one-stop-shop (OSS) return (see
// domain/vatreturn). JWT-protected, mounted under /api/v1 behind the
// Financial module. Run `go generate ./...` after editing openapi.yaml to
// regenerate vatreturn.gen.go -- never hand-edit it.
package vatreturn

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
