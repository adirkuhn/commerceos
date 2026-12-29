package ai

import (
	"net/http"

	"github.com/adirkuhn/commerceos/internal/netguard"
)

// outboundHTTPClient is every provider's HTTP client. A tenant's AI
// connection may set its base URL, so the client dials only addresses the
// outbound policy allows (OUTBOUND_ALLOW_PRIVATE lets a self-hosted model
// on a private address through). No overall timeout: answers can stream
// for long; the caller's context bounds them.
func outboundHTTPClient() *http.Client {
	return netguard.Default().ClientNoTimeout()
}
