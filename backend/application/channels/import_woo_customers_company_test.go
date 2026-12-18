package channels_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

// A webshop buyer who filled in only the billing company at checkout gets
// that company as its company name, when it has none. The customer's type
// is never changed, and a company name it has is never replaced.

func wooCustomerWithBillingCompany(company string) integrationsDomain.WooCustomer {
	w := simpleWooCustomer()
	w.Billing.Company = company
	return w
}

func companyNameEvents(o *eventrecordtest.Outbox) []eventrecordtest.Event {
	var out []eventrecordtest.Event
	for _, e := range customerVATEvents(o) {
		if _, ok := e.Changes()["company_name"]; ok {
			out = append(out, e)
		}
	}
	return out
}

func requireCompanyNameEvent(t *testing.T, o *eventrecordtest.Outbox, customerID, company string) {
	t.Helper()
	got := companyNameEvents(o)
	require.Len(t, got, 1, "one customers.customer.updated for the company name, recorded: %v", o.Subjects())
	assert.Equal(t, customerID, got[0].Payload["entity_id"])
	assert.Equal(t, map[string][2]any{"company_name": {"", company}}, got[0].Changes())
	assert.Equal(t, "from_billing_company", got[0].Data()["reason"])
}

func TestImportWooCustomers_aNewCustomerTakesItsBillingCompanyAsCompanyName(t *testing.T) {
	h := newCustomersHarness(map[int][]integrationsDomain.WooCustomer{1: {wooCustomerWithBillingCompany(" Example BV ")}})
	outbox := &eventrecordtest.Outbox{}
	uc := appchannels.NewImportWooCustomersUseCase(newMockGormDB(t, 3), h.connRepo, h.wooFactory, testEncryptionSecret, h.customerRepo, outbox)

	result, err := uc.Execute(context.Background(), appchannels.ImportWooCustomersInput{ConnectionID: "conn-1"})

	require.NoError(t, err)
	assert.Empty(t, result.Errors)
	require.Len(t, h.customerRepo.created, 1)
	created := h.customerRepo.byID["customer-1"]
	assert.Equal(t, "Example BV", created.CompanyName)
	assert.Equal(t, customersDomain.Type(""), created.Type, "the type is left as it was: private")
	assert.Equal(t, " Example BV ", created.Billing.Company, "the address line stays as the shop has it")
	requireCompanyNameEvent(t, outbox, "customer-1", "Example BV")
}

func TestImportWooCustomers_aNewCustomerWithoutBillingCompanyGetsNoCompanyName(t *testing.T) {
	h := newCustomersHarness(map[int][]integrationsDomain.WooCustomer{1: {wooCustomerWithBillingCompany("  ")}})
	outbox := &eventrecordtest.Outbox{}
	uc := appchannels.NewImportWooCustomersUseCase(newMockGormDB(t, 3), h.connRepo, h.wooFactory, testEncryptionSecret, h.customerRepo, outbox)

	_, err := uc.Execute(context.Background(), appchannels.ImportWooCustomersInput{ConnectionID: "conn-1"})

	require.NoError(t, err)
	assert.Empty(t, h.customerRepo.byID["customer-1"].CompanyName)
	assert.Empty(t, companyNameEvents(outbox))
}

func TestImportWooCustomers_reRunningTheImportChangesNothing(t *testing.T) {
	h := newCustomersHarness(map[int][]integrationsDomain.WooCustomer{1: {wooCustomerWithBillingCompany("Example BV")}})
	first := &eventrecordtest.Outbox{}
	_, err := appchannels.NewImportWooCustomersUseCase(newMockGormDB(t, 3), h.connRepo, h.wooFactory, testEncryptionSecret, h.customerRepo, first).
		Execute(context.Background(), appchannels.ImportWooCustomersInput{ConnectionID: "conn-1"})
	require.NoError(t, err)
	h.customerRepo.byWooID[42] = h.customerRepo.byID["customer-1"]
	h.wooClient.customersCalls = 0

	again := &eventrecordtest.Outbox{}
	result, err := appchannels.NewImportWooCustomersUseCase(newMockGormDB(t, 2), h.connRepo, h.wooFactory, testEncryptionSecret, h.customerRepo, again).
		Execute(context.Background(), appchannels.ImportWooCustomersInput{ConnectionID: "conn-1"})

	require.NoError(t, err)
	assert.Equal(t, 1, result.Skipped)
	assert.Len(t, h.customerRepo.created, 1)
	assert.Empty(t, h.customerRepo.updated)
	assert.Empty(t, again.Events, "nothing recorded the second time")
}

func TestImportWooCustomers_aLinkedCustomerWithoutCompanyNameTakesTheBillingCompany(t *testing.T) {
	h := newCustomersHarness(map[int][]integrationsDomain.WooCustomer{1: {wooCustomerWithBillingCompany("Example BV")}})
	h.customerRepo.byID = map[string]customersDomain.Customer{"here-1": {ID: "here-1", FirstName: "J.", Email: "jane@example.com"}}
	outbox := &eventrecordtest.Outbox{}
	uc := appchannels.NewImportWooCustomersUseCase(newMockGormDB(t, 4), h.connRepo, h.wooFactory, testEncryptionSecret, h.customerRepo, outbox).
		WithParties(&stubPartyFinder{byEmail: map[string]string{"jane@example.com": "here-1"}})

	result, err := uc.Execute(context.Background(), appchannels.ImportWooCustomersInput{ConnectionID: "conn-1"})

	require.NoError(t, err)
	assert.Equal(t, 1, result.Linked)
	require.Len(t, h.customerRepo.updated, 1, "one write: the link and the company name together")
	linked := h.customerRepo.byID["here-1"]
	assert.Equal(t, "Example BV", linked.CompanyName)
	assert.Equal(t, customersDomain.Type(""), linked.Type)
	requireCompanyNameEvent(t, outbox, "here-1", "Example BV")
}

func TestImportWooCustomers_aLinkedCustomerKeepsItsOwnCompanyName(t *testing.T) {
	h := newCustomersHarness(map[int][]integrationsDomain.WooCustomer{1: {wooCustomerWithBillingCompany("Example BV")}})
	h.customerRepo.byID = map[string]customersDomain.Customer{"here-1": {
		ID: "here-1", Type: customersDomain.TypeCompany, CompanyName: "Example Holding", Email: "jane@example.com"}}
	outbox := &eventrecordtest.Outbox{}
	uc := appchannels.NewImportWooCustomersUseCase(newMockGormDB(t, 4), h.connRepo, h.wooFactory, testEncryptionSecret, h.customerRepo, outbox).
		WithParties(&stubPartyFinder{byEmail: map[string]string{"jane@example.com": "here-1"}})

	_, err := uc.Execute(context.Background(), appchannels.ImportWooCustomersInput{ConnectionID: "conn-1"})

	require.NoError(t, err)
	linked := h.customerRepo.byID["here-1"]
	assert.Equal(t, "Example Holding", linked.CompanyName)
	assert.Equal(t, customersDomain.TypeCompany, linked.Type)
	assert.Empty(t, companyNameEvents(outbox))
}

// The order import's own customer step does the same for a buyer it
// creates, when the order shows a business: a VAT number with the company.
func TestImportWooOrders_aNewCustomerFromTheOrderTakesTheBillingCompany(t *testing.T) {
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wooOrderWithVAT("Example BV", "XX000000001")}})

	runWooOrderImport(t, h)

	require.Len(t, h.customerRepo.created, 1)
	c := h.customerRepo.byID["customer-1"]
	assert.Equal(t, "Example BV", c.CompanyName)
	assert.Equal(t, customersDomain.Type(""), c.Type, "never made a company by the import")
	requireCompanyNameEvent(t, h.outbox, "customer-1", "Example BV")
}

// A company typed on an order without a VAT number may be a private
// buyer's employer: the new customer gets no company name from it, so
// its later invoices are not addressed to that company (#176).
func TestImportWooOrders_aNewCustomerFromAnOrderWithOnlyACompanyGetsNoCompanyName(t *testing.T) {
	wo := simpleWooOrder()
	wo.Billing.Company = "Example BV"
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wo}})

	runWooOrderImport(t, h)

	require.Len(t, h.customerRepo.created, 1)
	c := h.customerRepo.byID["customer-1"]
	assert.Empty(t, c.CompanyName)
	assert.Equal(t, customersDomain.Type(""), c.Type)
	assert.Equal(t, "Example BV", c.Billing.Company, "the billing address keeps what the buyer typed")
	assert.Empty(t, companyNameEvents(h.outbox))
}

// A buyer the order finds (already a customer) is left alone: existing
// customers are filled only by the repair, on request.
func TestImportWooOrders_anExistingBuyerIsNotGivenACompanyName(t *testing.T) {
	wo := simpleWooOrder()
	wo.Billing.Company = "Example BV"
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wo}})
	knownBuyer(h, customersDomain.Customer{FirstName: "Jane", LastName: "Doe"})

	runWooOrderImport(t, h)

	assert.Empty(t, h.customerRepo.byID["cust-1"].CompanyName)
	assert.Empty(t, companyNameEvents(h.outbox))
}
