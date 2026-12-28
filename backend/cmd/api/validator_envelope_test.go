package main

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// groupsNotTried are the OpenAPI specs the walk below skips, each with
// the reason. Keep it short.
var groupsNotTried = map[string]string{
	"pos":                  "the lm2 license check answers before the contract check (same validator, middleware.OpenAPIValidator)",
	"integrationscallback": "the WooCommerce connect callback is mounted on the root router without a contract check",
	"webhooks":             "inbound webhooks are mounted on the root router without a contract check; the provider's signature is checked instead",
}

// groupsWithNothingToBreak are the specs where no route takes a JSON
// body or a typed query parameter, so no request can break the contract.
// Their groups are built with middleware.OpenAPIValidator like the rest
// (TestNoValidatorBypassesTheEnvelope). A route added there that can be
// broken takes the spec off this list.
var groupsWithNothingToBreak = []string{"bolconfirmations", "emailchangeonline", "notifications", "reviews", "scanning", "setup", "whatsapp"}

// superAdminAcrossTenants passes every role gate and, with no tenant, every
// module gate (RequireModule), so a request reaches the contract check.
func superAdminAcrossTenants(t *testing.T) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{
		UserID: "00000000-0000-0000-0000-000000000001",
		Role:   middleware.RoleSuperAdmin,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}).SignedString([]byte(routeTestSecret))
	require.NoError(t, err)
	return tok
}

var specParam = regexp.MustCompile(`\{([^}]+)\}`)

// TestEveryValidatedGroupAnswersInTheEnvelope (#247): every route group
// checked against an OpenAPI spec refuses a request that breaks it with
// 400 and the standard envelope (VALIDATION_ERROR), not a library's own
// {"error": "<schema dump>"}. For each spec, every route the API serves
// whose JSON body is an object or a list gets a JSON string instead, and
// every other one with a typed or listed query parameter gets a value that
// is neither. A spec where no route can be tried is listed in
// groupsWithNothingToBreak.
func TestEveryValidatedGroupAnswersInTheEnvelope(t *testing.T) {
	r := testRouter(t)
	served := map[string]bool{}
	for _, rt := range r.Routes() {
		served[middleware.RouteKey(rt.Method, rt.Path)] = true
	}
	tok := superAdminAcrossTenants(t)
	files, err := filepath.Glob(filepath.Join("..", "..", "api", "*", "openapi.yaml"))
	require.NoError(t, err)
	require.NotEmpty(t, files)

	var untried []string
	for _, file := range files {
		name := filepath.Base(filepath.Dir(file))
		if _, skip := groupsNotTried[name]; skip {
			continue
		}
		doc, err := openapi3.NewLoader().LoadFromFile(file)
		require.NoError(t, err, file)
		tried := 0
		for path, item := range doc.Paths.Map() {
			for method, op := range item.Operations() {
				ginPath := "/api/v1" + specParam.ReplaceAllString(path, ":$1")
				key := middleware.RouteKey(method, ginPath)
				if !served[key] {
					continue
				}
				target, body := concretePath(ginPath), `"not the body"`
				if !takesAJSONBody(op) {
					param := typedQueryParam(item, op)
					if param == "" {
						continue
					}
					target, body = target+"?"+param+"=not-a-value", ""
				}
				tried++
				w := httptest.NewRecorder()
				req := httptest.NewRequest(method, target, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+tok)
				r.ServeHTTP(w, req)

				var envelope map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope), "%s (%s): %s", key, name, w.Body.String())
				if !assert.Equal(t, http.StatusBadRequest, w.Code, "%s (%s): %s", key, name, w.Body.String()) {
					continue
				}
				assert.Equal(t, "null", string(envelope["data"]), "%s (%s): the envelope has data null", key, name)
				assert.Equal(t, "VALIDATION_ERROR", apiError(w).Code, "%s (%s): %s", key, name, w.Body.String())
			}
		}
		if tried == 0 {
			untried = append(untried, name)
		}
	}
	slices.Sort(untried)
	assert.Equal(t, groupsWithNothingToBreak, untried, "every spec with no route the walk could try is listed in groupsWithNothingToBreak, and only those")
}

// typedQueryParam is a query parameter of the operation (or its path)
// that "not-a-value" breaks: a number, a boolean or a listed value.
func typedQueryParam(item *openapi3.PathItem, op *openapi3.Operation) string {
	for _, params := range []openapi3.Parameters{op.Parameters, item.Parameters} {
		for _, p := range params {
			if p.Value == nil || p.Value.In != openapi3.ParameterInQuery || p.Value.Schema == nil || p.Value.Schema.Value == nil {
				continue
			}
			s := p.Value.Schema.Value
			if len(s.Enum) > 0 || (s.Type != nil && (s.Type.Is("integer") || s.Type.Is("number") || s.Type.Is("boolean"))) {
				return p.Value.Name
			}
		}
	}
	return ""
}

// takesAJSONBody: the operation's body is a JSON object or list, which a
// JSON string never matches.
func takesAJSONBody(op *openapi3.Operation) bool {
	if op.RequestBody == nil || op.RequestBody.Value == nil {
		return false
	}
	media := op.RequestBody.Value.Content.Get("application/json")
	if media == nil || media.Schema == nil || media.Schema.Value == nil {
		return false
	}
	typ := media.Schema.Value.Type
	return typ != nil && (typ.Is("object") || typ.Is("array"))
}

// TestNoValidatorBypassesTheEnvelope (#247): the API builds every
// OpenAPI request validator with middleware.OpenAPIValidator. The library's
// own validator answers {"error": "..."}, so no production code imports it.
func TestNoValidatorBypassesTheEnvelope(t *testing.T) {
	const library = "github.com/oapi-codegen/gin-middleware"
	root := filepath.Join("..", "..")
	var users []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if base := d.Name(); base == "node_modules" || base == "testdata" || (strings.HasPrefix(base, ".") && path != root) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); p == library {
				users = append(users, path)
			}
		}
		return nil
	})
	require.NoError(t, err)
	assert.Empty(t, users, "build the validator with middleware.OpenAPIValidator, which answers in the standard envelope")
}
