package middleware

import (
	"log"
	"time"

	"github.com/gin-gonic/gin"
)

// SlowRequestThreshold is how long a request may take before
// SlowRequestLogger writes it down.
const SlowRequestThreshold = 250 * time.Millisecond

// SlowRequestLogger logs each request that took at least threshold: its
// method, URL (a file link's ticket left out, see RedactURL), status and
// how long it took. Quiet for the rest, so the log shows the slow screens
// and only those.
func SlowRequestLogger(threshold time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		if took := time.Since(start); took >= threshold {
			log.Printf("slow request: %s %s status=%d took=%dms",
				c.Request.Method, RedactURL(c.Request.URL.String()), c.Writer.Status(), took.Milliseconds())
		}
	}
}
