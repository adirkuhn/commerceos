package channels

import (
	"testing"

	"github.com/stretchr/testify/assert"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// awaiting_payment is CommerceOS's own status; Woo's nearest is on-hold
// (stock taken, payment still to come). The echo is not pushed again.
func TestWooStatus_awaitingPaymentGoesOutAsOnHold(t *testing.T) {
	assert.Equal(t, "on-hold", wooStatusBySalesOrderStatus[omsDomain.SalesOrderStatusAwaitingPayment])
	assert.False(t, wooStatusNeedsRepush(omsDomain.SalesOrderStatusAwaitingPayment, "on-hold"))
	// Woo moving it on (paid or cancelled there) is brought in by the
	// import, not overwritten by a repush.
	assert.False(t, wooStatusNeedsRepush(omsDomain.SalesOrderStatusAwaitingPayment, "processing"))
}
