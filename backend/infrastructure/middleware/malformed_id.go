package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// CodeNotFound is the API error code of a record that does not exist.
const CodeNotFound = "NOT_FOUND"

// idParamName and idParamSuffixes name the path parameters that carry a
// record id: "id" itself and camelCase "...Id"/"...ID" (productId, skuId).
// Every record id in CommerceOS is a uuid. Parameters that are not
// (lm2's user_id, a dead letter's stream/seq, a shop's key) use other names.
const idParamName = "id"

var idParamSuffixes = []string{"Id", "ID"}

// externalIDParams are id parameters that carry another system's id, not
// a CommerceOS uuid: webhookId is the provider's own webhook subscription
// id (a WooCommerce number).
var externalIDParams = map[string]bool{"webhookId": true}

// RejectMalformedIDs answers 404 NOT_FOUND when an id path parameter is not
// a uuid: such an id names no record. Without it the id reached Postgres,
// which refused it as a uuid, and the handler answered 500.
func RejectMalformedIDs() gin.HandlerFunc {
	return func(c *gin.Context) {
		for _, p := range c.Params {
			if !isIDParam(p.Key) {
				continue
			}
			if _, err := uuid.Parse(p.Value); err != nil {
				Fail(c, http.StatusNotFound, CodeNotFound, "not found")
				return
			}
		}
		c.Next()
	}
}

func isIDParam(name string) bool {
	if externalIDParams[name] {
		return false
	}
	if name == idParamName {
		return true
	}
	for _, suffix := range idParamSuffixes {
		if strings.HasSuffix(name, suffix) && len(name) > len(suffix) {
			return true
		}
	}
	return false
}
