package middleware

import (
	"errors"
	"github.com/adirkuhn/commerceos/domain/errs"
	"net/http"

	"github.com/gin-gonic/gin"
)

type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Detail is an upstream provider's own reason for a coded error that
	// carries one (errs.NewWithCause), shown after the translated text.
	Detail string `json:"detail,omitempty"`
}

type APIResponse struct {
	Data  any       `json:"data"`
	Error *APIError `json:"error"`
}

func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, APIResponse{Data: data})
}

func Fail(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, APIResponse{Error: &APIError{Code: code, Message: message}})
}

// NotFoundRoute answers a path no route serves (engine.NoRoute): 404
// NOT_FOUND in the envelope, not Gin's plain-text "404 page not found".
func NotFoundRoute(c *gin.Context) {
	Fail(c, http.StatusNotFound, errs.ErrRouteNotFound.Code(), errs.ErrRouteNotFound.Error())
}

// MethodNotAllowed answers a served path asked with a method it does not
// take (engine.NoMethod, with HandleMethodNotAllowed on): 405
// METHOD_NOT_ALLOWED in the envelope. Gin has already set the Allow header.
func MethodNotAllowed(c *gin.Context) {
	Fail(c, http.StatusMethodNotAllowed, errs.ErrMethodNotAllowed.Code(), errs.ErrMethodNotAllowed.Error())
}

// ErrorHandler maps domain errors to HTTP responses. Register as gin middleware.
func ErrorHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if len(c.Errors) == 0 {
			return
		}
		err := c.Errors.Last().Err
		switch {
		case errors.Is(err, ErrNotFound):
			Fail(c, http.StatusNotFound, "NOT_FOUND", err.Error())
		case errors.Is(err, ErrUnprocessable):
			Fail(c, http.StatusUnprocessableEntity, "UNPROCESSABLE", err.Error())
		default:
			Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
		}
	}
}

var (
	ErrNotFound      = errors.New("resource not found")
	ErrUnprocessable = errors.New("unprocessable entity")
)

// FailErr responds with a domain error: a coded error (domain/errs) sends
// its own code and plain sentence, which clients translate; any other
// error sends fallbackCode with err's text.
func FailErr(c *gin.Context, status int, fallbackCode string, err error) {
	if code, message, ok := errs.CodeOf(err); ok {
		detail, _ := errs.DetailOf(err)
		c.AbortWithStatusJSON(status, APIResponse{Error: &APIError{Code: code, Message: message, Detail: detail}})
		return
	}
	Fail(c, status, fallbackCode, err.Error())
}
