// Package filelinks holds the OpenAPI spec (source of truth) for file
// links: a short-lived address of one of a sales document's files that a
// browser tab can open without the Authorization header, its last path
// segment the file's name, so the file is saved under that name. Making a
// link takes the JWT; opening one is public (the link's ticket is the
// credential). Run `go generate ./...` after editing openapi.yaml -- never
// hand-edit filelinks.gen.go.
package filelinks

//go:generate go tool oapi-codegen -config oapi-codegen-config.yaml openapi.yaml
