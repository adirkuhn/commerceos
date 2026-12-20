package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gin-gonic/gin"
)

// contractMessage is the message of every request the OpenAPI contract
// refuses; detail says which field and why.
const contractMessage = "request does not match the API contract"

// OpenAPIValidator checks each request of a route group against the
// group's OpenAPI contract before its handler runs. Every validated group
// is built through it (#247), so a refusal always answers in the standard
// envelope (OpenAPIValidationError), never a library's own shape.
func OpenAPIValidator(spec *openapi3.T) gin.HandlerFunc {
	router, err := gorillamux.NewRouter(spec)
	if err != nil {
		// A spec that doesn't build a router is a programming error found
		// at startup, as with the generated GetSpec.
		panic(err)
	}
	return func(c *gin.Context) {
		route, pathParams, err := router.FindRoute(c.Request)
		if err == nil {
			err = openapi3filter.ValidateRequest(c.Request.Context(), &openapi3filter.RequestValidationInput{
				Request: c.Request, PathParams: pathParams, Route: route,
				Options: &openapi3filter.Options{},
			})
		}
		if err != nil {
			OpenAPIValidationError(c, err)
			return
		}
		c.Next()
	}
}

// OpenAPIValidationError answers a request the OpenAPI validator refused:
// 400 VALIDATION_ERROR with a short message and, in detail, the field and
// the reason -- no schema dump. A route the contract doesn't list is 404
// NOT_FOUND; a failed security requirement 401 UNAUTHORIZED.
func OpenAPIValidationError(c *gin.Context, err error) {
	var routeErr *routers.RouteError
	var secErr *openapi3filter.SecurityRequirementsError
	switch {
	case errors.As(err, &routeErr):
		Fail(c, http.StatusNotFound, "NOT_FOUND", "no such route in the API contract")
	case errors.As(err, &secErr):
		Fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "missing or invalid credentials")
	default:
		c.AbortWithStatusJSON(http.StatusBadRequest, APIResponse{Error: &APIError{
			Code: "VALIDATION_ERROR", Message: contractMessage, Detail: contractDetail(err),
		}})
	}
}

// contractDetail names what the request got wrong: "query parameter
// limit: number must be at least 1", "/tags: value must be an array",
// `property "name" is missing`.
func contractDetail(err error) string {
	var where string
	var reqErr *openapi3filter.RequestError
	if errors.As(err, &reqErr) && reqErr.Parameter != nil {
		where = reqErr.Parameter.In + " parameter " + reqErr.Parameter.Name
	}
	var schemaErr *openapi3.SchemaError
	if errors.As(err, &schemaErr) {
		if p := schemaErr.JSONPointer(); len(p) > 0 && where == "" {
			where = "/" + strings.Join(p, "/")
		}
		// The innermost reason: an allOf/oneOf wraps the one that failed.
		deepest := schemaErr
		for deepest.Origin != nil {
			var inner *openapi3.SchemaError
			if !errors.As(deepest.Origin, &inner) {
				break
			}
			deepest = inner
		}
		return joinDetail(where, deepest.Reason)
	}
	reason := ""
	if reqErr != nil {
		reason = reqErr.Reason
		if reason == "" && reqErr.Err != nil {
			reason = reqErr.Err.Error()
		}
	}
	return joinDetail(where, reason)
}

func joinDetail(where, reason string) string {
	reason, _, _ = strings.Cut(reason, "\n")
	if len(reason) > 200 {
		reason = reason[:200] + "…"
	}
	switch {
	case where == "":
		return reason
	case reason == "":
		return where
	}
	return where + ": " + reason
}
