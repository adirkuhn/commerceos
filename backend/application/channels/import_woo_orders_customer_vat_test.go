package channels_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// The VAT number a buyer gives on a webshop order is copied onto the
// order's customer when the customer has none and is the order's billing
// company. A customer without a company name never takes one: the number
// would be another company's under a person's name. An existing number is
// never overwritten.

func wooOrderWithVAT(company, vatNumber string) integrationsDomain.WooOrder {
	wo := simpleWooOrder()
	wo.Billing.Company = company
	wo.MetaData = []integrationsDomain.WooMetaData{{Key: "_billing_vat_number", Value: vatNumber}}
	return wo
}

// knownBuyer is the customer the order's billing email finds.
func knownBuyer(h *ordersHarness, c customersDomain.Customer) {
	c.ID, c.Email = "cust-1", "jane@example.com"
	h.customerRepo.byEmail[c.Email] = c
	h.customerRepo.byID = map[string]customersDomain.Customer{c.ID: c}
}

func customerVATEvents(o *eventrecordtest.Outbox) []eventrecordtest.Event {
	var out []eventrecordtest.Event
	for _, e := range o.Events {
		if e.Subject == events.CustomerUpdated.Subject {
			out = append(out, e)
		}
	}
	return out
}

func requireVATCopiedEvent(t *testing.T, h *ordersHarness, customerID, vatNumber, orderID string) {
	t.Helper()
	got := customerVATEvents(h.outbox)
	require.Len(t, got, 1, "one customers.customer.updated, recorded: %v", h.outbox.Subjects())
	assert.Equal(t, customerID, got[0].Payload["entity_id"])
	assert.Equal(t, map[string][2]any{"vat_number": {"", vatNumber}}, got[0].Changes())
	assert.Equal(t, "from_order", got[0].Data()["reason"])
	assert.Equal(t, orderID, got[0].Data()["sales_order_id"])
}

func TestImportWooOrders_copiesTheVATNumberOntoACustomerUnderTheSameCompany(t *testing.T) {
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wooOrderWithVAT("example shop bv", "XX000000001")}})
	knownBuyer(h, customersDomain.Customer{Type: customersDomain.TypeCompany, CompanyName: "Example Shop B.V."})

	runWooOrderImport(t, h)

	assert.Equal(t, "XX000000001", h.customerRepo.byID["cust-1"].VATNumber)
	assert.Equal(t, "Example Shop B.V.", h.customerRepo.byID["cust-1"].CompanyName, "nothing else changes")
	requireVATCopiedEvent(t, h, "cust-1", "XX000000001", "sales-order-1")
}

func TestImportWooOrders_neverCopiesTheVATNumberOntoACustomerWithoutACompanyName(t *testing.T) {
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wooOrderWithVAT("Example Supplies B.V.", "XX000000002")}})
	knownBuyer(h, customersDomain.Customer{FirstName: "Jane", LastName: "Doe"})

	runWooOrderImport(t, h)

	assert.Empty(t, h.customerRepo.byID["cust-1"].VATNumber)
	assert.Empty(t, h.customerRepo.updated)
	assert.Empty(t, customerVATEvents(h.outbox))
}

func TestImportWooOrders_anOrderWithoutABillingCompanyGivesNoVATNumber(t *testing.T) {
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wooOrderWithVAT("", "XX000000002")}})
	knownBuyer(h, customersDomain.Customer{Type: customersDomain.TypeCompany, CompanyName: "Example Shop B.V."})

	runWooOrderImport(t, h)

	assert.Empty(t, h.customerRepo.byID["cust-1"].VATNumber)
	assert.Empty(t, customerVATEvents(h.outbox))
}

func TestImportWooOrders_aNewCustomerFromTheOrderGetsItsVATNumber(t *testing.T) {
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wooOrderWithVAT("Example Shop B.V.", " XX000000003 ")}})

	runWooOrderImport(t, h)

	require.Len(t, h.customerRepo.created, 1)
	assert.Equal(t, "Example Shop B.V.", h.customerRepo.byID["customer-1"].CompanyName)
	assert.Equal(t, "XX000000003", h.customerRepo.byID["customer-1"].VATNumber)
	got := customerVATEvents(h.outbox)
	require.NotEmpty(t, got)
	assert.Equal(t, map[string][2]any{"vat_number": {"", "XX000000003"}}, got[len(got)-1].Changes())
}

func TestImportWooOrders_aNewCustomerFromAnOrderWithoutACompanyGetsNoVATNumber(t *testing.T) {
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wooOrderWithVAT("", "XX000000003")}})

	runWooOrderImport(t, h)

	require.Len(t, h.customerRepo.created, 1)
	assert.Empty(t, h.customerRepo.byID["customer-1"].VATNumber)
	assert.Empty(t, customerVATEvents(h.outbox))
}

func TestImportWooOrders_neverCopiesTheVATNumberOntoAnotherCompany(t *testing.T) {
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wooOrderWithVAT("Example Supplies B.V.", "XX000000004")}})
	knownBuyer(h, customersDomain.Customer{Type: customersDomain.TypeCompany, CompanyName: "Example Shop B.V."})

	runWooOrderImport(t, h)

	assert.Empty(t, h.customerRepo.byID["cust-1"].VATNumber)
	assert.Empty(t, h.customerRepo.updated)
	assert.Empty(t, customerVATEvents(h.outbox))
}

func TestImportWooOrders_neverOverwritesTheCustomersVATNumber(t *testing.T) {
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wooOrderWithVAT("Example Shop B.V.", "XX000000005")}})
	knownBuyer(h, customersDomain.Customer{Type: customersDomain.TypeCompany, CompanyName: "Example Shop B.V.", VATNumber: "NL123456782B01"})

	runWooOrderImport(t, h)

	assert.Equal(t, "NL123456782B01", h.customerRepo.byID["cust-1"].VATNumber)
	assert.Empty(t, h.customerRepo.updated)
	assert.Empty(t, customerVATEvents(h.outbox))
}

func TestImportWooOrders_anOrderWithoutAVATNumberLeavesTheCustomerAlone(t *testing.T) {
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {simpleWooOrder()}})
	knownBuyer(h, customersDomain.Customer{FirstName: "Jane", LastName: "Doe"})

	runWooOrderImport(t, h)

	assert.Empty(t, h.customerRepo.updated)
	assert.Empty(t, customerVATEvents(h.outbox))
}

// An order synced again with a VAT number it did not have before passes
// it on to its customer too.
func TestImportWooOrders_aReSyncCopiesTheVATNumberOntoTheOrdersCustomer(t *testing.T) {
	wo := wooOrderWithVAT("Example Shop B.V.", "XX000000006")
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wo}})
	h.customerRepo.byID = map[string]customersDomain.Customer{"cust-1": {ID: "cust-1", CompanyName: "Example Shop B.V."}}
	h.salesOrderRepo.byExternalID["501"] = omsDomain.SalesOrder{
		ID: "so-1", Status: omsDomain.SalesOrderStatusProcessing, CustomerID: strPtr("cust-1"),
		Billing: matchingBilling, Shipping: matchingShipping, ShippingMethod: matchingShippingMethod, ShippingMethodTitle: matchingShippingMethodTitle,
	}

	result := runWooOrderImport(t, h)

	assert.Equal(t, 1, result.Updated)
	assert.Equal(t, "XX000000006", h.customerRepo.byID["cust-1"].VATNumber)
	requireVATCopiedEvent(t, h, "cust-1", "XX000000006", "so-1")
}

// A re-sync that changes nothing on the order does not look at the
// customer again.
func TestImportWooOrders_anUnchangedReSyncDoesNotLookAtTheCustomer(t *testing.T) {
	wo := wooOrderWithVAT("", "XX000000007")
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wo}})
	h.customerRepo.byID = map[string]customersDomain.Customer{"cust-1": {ID: "cust-1"}}
	billing := matchingBilling
	billing.VATNumber = "XX000000007"
	h.salesOrderRepo.byExternalID["501"] = omsDomain.SalesOrder{
		ID: "so-1", Status: omsDomain.SalesOrderStatusProcessing, CustomerID: strPtr("cust-1"),
		Billing: billing, Shipping: matchingShipping, ShippingMethod: matchingShippingMethod, ShippingMethodTitle: matchingShippingMethodTitle,
	}

	result := runWooOrderImport(t, h)

	assert.Equal(t, 1, result.Unchanged)
	assert.Empty(t, h.customerRepo.updated)
}
