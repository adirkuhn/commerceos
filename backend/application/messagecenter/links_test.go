package messagecenter

import (
	"testing"

	"github.com/stretchr/testify/assert"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func TestLinks(t *testing.T) {
	cust := "cust-1"
	order := &loadedOrder{order: &omsDomain.SalesOrder{ID: "order-1", CustomerID: &cust}}

	o, c := links(mcDomain.AudienceCustomer, order)
	assert.Equal(t, "order-1", o)
	assert.Equal(t, "cust-1", c, "a customer's message is linked to them")

	o, c = links(mcDomain.AudienceStaff, order)
	assert.Equal(t, "order-1", o)
	assert.Empty(t, c, "a staff email is not one sent to the customer")

	order.customer = &customersDomain.Customer{ID: "cust-2"}
	_, c = links(mcDomain.AudienceCustomer, order)
	assert.Equal(t, "cust-2", c)

	o, c = links(mcDomain.AudienceCustomer, nil)
	assert.Empty(t, o+c, "a trigger without an order links nothing")
}

func TestPendingSend_dedupeKey(t *testing.T) {
	s := pendingSend{ruleID: "r", channel: "email", to: "A@x.nl"}
	k := s.dedupeKey("evt-1")
	assert.Equal(t, k, pendingSend{ruleID: "r", channel: "email", to: "a@x.nl"}.dedupeKey("evt-1"), "addresses compare case-insensitively")
	assert.NotEqual(t, k, s.dedupeKey("evt-2"))
	assert.LessOrEqual(t, len(k), mcDomain.MaxDedupeKey)
	assert.Empty(t, s.dedupeKey(""))
}
