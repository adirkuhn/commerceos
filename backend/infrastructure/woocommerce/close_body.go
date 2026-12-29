package woocommerce

import (
	"io"
	"log"
)

// closeBody closes a response body that was read already. Its error
// changes nothing for the caller, so it is logged, not returned.
func closeBody(body io.Closer) {
	if err := body.Close(); err != nil {
		log.Printf("woocommerce: close response body: %v", err)
	}
}
