package middleware_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

const validatorSpec = `
openapi: 3.0.3
info: { title: t, version: "1" }
servers:
  - url: /api/v1
paths:
  /things:
    get:
      parameters:
        - { name: limit, in: query, schema: { type: integer, minimum: 1 } }
      responses: { '200': { description: ok } }
  /things/{id}:
    parameters:
      - { name: id, in: path, required: true, schema: { type: string, pattern: '^[0-9a-f-]{36}$' } }
    put:
      requestBody:
        required: true
        content: { application/json: { schema: { $ref: '#/components/schemas/ThingInput' } } }
      responses: { '200': { description: ok } }
components:
  schemas:
    ThingInput:
      type: object
      required: [name]
      additionalProperties: false
      properties:
        name: { type: string, minLength: 1 }
        tags: { type: array, items: { type: string } }
`

func validatedRouter(t *testing.T) *gin.Engine {
	t.Helper()
	spec, err := openapi3.NewLoader().LoadFromData([]byte(validatorSpec))
	require.NoError(t, err)
	require.NoError(t, spec.Validate(t.Context()))
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.OpenAPIValidator(spec))
	ok := func(c *gin.Context) { middleware.OK(c, "passed") }
	g.GET("/things", ok)
	g.PUT("/things/:id", ok)
	g.POST("/not-in-the-spec", ok)
	return r
}

func validate(r *gin.Engine, method, path, body string) (*httptest.ResponseRecorder, map[string]any) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

const thing = "/api/v1/things/3f1c2a7e-8b4d-4c1e-9a0b-5d6e7f8a9b0c"

// #247: a request the OpenAPI contract refuses answers in the standard
// envelope with VALIDATION_ERROR, a short message and the field it is
// about -- not the library's {"error": "<schema dump>"}.
func TestOpenAPIValidator_refusalIsTheStandardEnvelope(t *testing.T) {
	r := validatedRouter(t)
	cases := []struct {
		name, method, path, body, detail string
	}{
		{"missing property", http.MethodPut, thing, `{}`, `property "name" is missing`},
		{"wrong type", http.MethodPut, thing, `{"name":"a","tags":"x"}`, "/tags"},
		{"unknown property", http.MethodPut, thing, `{"name":"a","colour":"red"}`, "colour"},
		{"not an object", http.MethodPut, thing, `"x"`, "object"},
		{"bad query parameter", http.MethodGet, "/api/v1/things?limit=0", "", "query parameter limit"},
		{"bad path parameter", http.MethodPut, "/api/v1/things/not-a-uuid", `{"name":"a"}`, "path parameter id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, out := validate(r, tc.method, tc.path, tc.body)
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			require.Contains(t, out, "data")
			assert.Nil(t, out["data"])
			e, ok := out["error"].(map[string]any)
			require.True(t, ok, "error is the envelope's object: %s", w.Body.String())
			assert.Equal(t, "VALIDATION_ERROR", e["code"])
			assert.Equal(t, "request does not match the API contract", e["message"])
			detail, _ := e["detail"].(string)
			assert.Contains(t, detail, tc.detail)
			for _, internal := range []string{"#/components", "openapi3filter", "Schema:", "\n"} {
				assert.NotContains(t, detail, internal, "no schema internals")
			}
		})
	}
}

func TestOpenAPIValidator_letsAValidRequestThrough(t *testing.T) {
	r := validatedRouter(t)
	w, out := validate(r, http.MethodPut, thing, `{"name":"a","tags":["b"]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "passed", out["data"])
	w, _ = validate(r, http.MethodGet, "/api/v1/things?limit=5", "")
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

// A route the group serves but its contract doesn't list is a 404 in the
// envelope too.
func TestOpenAPIValidator_routeNotInTheContract(t *testing.T) {
	w, out := validate(validatedRouter(t), http.MethodPost, "/api/v1/not-in-the-spec", `{}`)
	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	e, ok := out["error"].(map[string]any)
	require.True(t, ok, w.Body.String())
	assert.Equal(t, "NOT_FOUND", e["code"])
}
