package middleware

import (
	"fmt"

	"github.com/gin-gonic/gin"
)

// UseTrustedProxies makes c.ClientIP() the client's address: the TCP peer,
// or, when that peer is one of the trusted proxies (CIDR ranges or single
// addresses), the right-most untrusted address in X-Forwarded-For. Without
// it Gin trusts every peer and reads X-Forwarded-For and X-Real-IP as the
// client sent them, so any client could pick the IP the rate limits key on.
// X-Real-IP is not read: one header, one rule.
func UseTrustedProxies(r *gin.Engine, proxies []string) error {
	if err := r.SetTrustedProxies(proxies); err != nil {
		return fmt.Errorf("trusted proxies: %w", err)
	}
	r.RemoteIPHeaders = []string{"X-Forwarded-For"}
	return nil
}
