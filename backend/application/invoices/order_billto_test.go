package invoices_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
)

// An invoice made from an order is addressed as the buyer filled in that
// order (#90); the customer record fills only what the order left empty.

// privateBuyer is a webshop customer typed private, without a company name.
func privateBuyer(d deps) {
	d.customers["cust-1"] = customersDomain.Customer{
		ID: "cust-1", Type: customersDomain.TypePrivate, FirstName: "Anna", LastName: "Bakker", Email: "anna@example.com",
		Billing: customersDomain.Address{Address1: "Oude Gracht 2", Postcode: "3511 AA", City: "Utrecht", Country: "NL", Email: "anna.billing@example.com"},
	}
}

func TestFromOrder_TheOrdersBillingCompanyWithThePersonInAttention(t *testing.T) {
	d := orderDeps()
	privateBuyer(d)
	d.orders.order.Billing = oms.Address{FirstName: "Anna", LastName: "Bakker", Company: "Example Supplies B.V.",
		Address1: "Industrieweg 10", Address2: "Unit 4", Postcode: "1000 AB", City: "Amsterdam", Country: "NL", Email: "orders@example.com"}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, invoices.BillTo{Name: "Example Supplies B.V.", Attention: "Anna Bakker", Address1: "Industrieweg 10", Address2: "Unit 4",
		Postcode: "1000 AB", City: "Amsterdam", Country: "NL", Email: "orders@example.com"}, inv.BillTo)
	assert.Equal(t, "cust-1", *inv.CustomerID, "still the customer's invoice")
}

func TestFromOrder_WithoutACompanyThePersonsNameAsToday(t *testing.T) {
	d := orderDeps()
	privateBuyer(d)
	d.orders.order.Billing = oms.Address{FirstName: "Anna", LastName: "Bakker", Address1: "Kade 5", Postcode: "3512 BB", City: "Utrecht", Country: "NL"}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "Anna Bakker", inv.BillTo.Name)
	assert.Empty(t, inv.BillTo.Attention, "no one to put to the attention of a person")
	assert.Equal(t, "Kade 5", inv.BillTo.Address1)
	assert.Equal(t, "anna.billing@example.com", inv.BillTo.Email, "the order has none: the customer's billing email")
}

func TestFromOrder_ACompanyCustomerKeepsItsNameAndVATNumber(t *testing.T) {
	d := orderDeps() // cust-1: company Example Shop B.V., its VAT number, attention Accounts
	d.orders.order.Billing = oms.Address{FirstName: "Jan", LastName: "Voorbeeld", Address1: "Kerkstraat 3", City: "Utrecht"}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "Example Shop B.V.", inv.BillTo.Name, "the order has no company: the customer's")
	assert.Equal(t, "NL123456782B01", inv.BillTo.VATNumber)
	assert.Equal(t, "Accounts", inv.BillTo.Attention, "the customer's own invoicing attention comes first")
	assert.Equal(t, "Kerkstraat 3", inv.BillTo.Address1, "the order's address")
}

// An address is taken as a whole, never mixed: the order's, as typed,
// when it has any of its lines, else the customer's.
func TestFromOrder_TheOrdersAddressAsAWholeEvenWithOnlyACity(t *testing.T) {
	d := orderDeps() // cust-1 has a full billing address in Utrecht
	d.orders.order.Billing = oms.Address{Company: "Example Supplies B.V.", City: "Amsterdam"}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, invoices.BillTo{Name: "Example Supplies B.V.", Attention: "Accounts", City: "Amsterdam",
		Email: "billing@example.com"}, inv.BillTo,
		"the order's city with an empty street, not the customer's street with the order's city")
}

func TestFromOrder_AnOrderWithoutAnAddressTakesTheCustomersWhole(t *testing.T) {
	d := orderDeps()
	d.orders.order.Billing = oms.Address{Company: "Example Supplies B.V.", Country: "BE", Email: "orders@example.com"}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, invoices.BillTo{Name: "Example Supplies B.V.", Attention: "Accounts", Address1: "Hoofdstraat 1", Postcode: "1234 AB",
		City: "Utrecht", Country: "NL", Email: "orders@example.com"}, inv.BillTo,
		"a country alone is no address: the customer's, country included; the order's email still; "+
			"another company than the customer's: not the customer's VAT number")
}

func TestFromOrder_AnOrderWithoutBillingIsAddressedAsTheCustomer(t *testing.T) {
	d := orderDeps()
	privateBuyer(d)

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, invoices.BillTo{Name: "Anna Bakker", Address1: "Oude Gracht 2", Postcode: "3511 AA", City: "Utrecht", Country: "NL",
		Email: "anna.billing@example.com"}, inv.BillTo)
}

func TestFromOrderUnder_ARulesInvoiceIsAddressedTheSameWay(t *testing.T) {
	d := orderDeps()
	privateBuyer(d)
	d.orders.order.Billing = oms.Address{FirstName: "Anna", LastName: "Bakker", Company: "Example Supplies B.V."}

	inv, err := d.service(t).FromOrderUnder(shopCtx(), "order-1", appinvoices.OrderTerms{WalkIn: true, WalkInName: "Kassaverkoop"})

	require.NoError(t, err)
	assert.Equal(t, "Example Supplies B.V.", inv.BillTo.Name)
	assert.Equal(t, "Anna Bakker", inv.BillTo.Attention)
}

// The VAT number the buyer gave on the order (#102, #104) comes before the
// customer's. Like the email it is not part of the address block: it is
// taken on its own, the order's else the customer's.
func TestFromOrder_TheOrdersVATNumberComesBeforeTheCustomers(t *testing.T) {
	d := orderDeps() // cust-1 has a VAT number of its own
	d.orders.order.Billing = oms.Address{Company: "Example Supplies B.V.", Address1: "Industrieweg 10", City: "Amsterdam", VATNumber: "XX000000001"}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "XX000000001", inv.BillTo.VATNumber)
}

// An order under the customer's own company, written its own way, and
// without a VAT number of its own takes the customer's.
func TestFromOrder_TheCustomersVATNumberUnderTheCustomersOwnCompany(t *testing.T) {
	d := orderDeps() // cust-1: Example Shop B.V., NL123456782B01
	d.orders.order.Billing = oms.Address{Company: "  example shop BV ", Address1: "Industrieweg 10", City: "Amsterdam", VATNumber: "  "}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "NL123456782B01", inv.BillTo.VATNumber)
}

// An order billed to another company than the customer's carries no VAT
// number: the customer's is not that company's, and a VAT number on the
// invoice would make it a business sale (no OSS, reverse charge).
func TestFromOrder_AnotherCompanyWithoutAVATNumberGetsNone(t *testing.T) {
	d := orderDeps() // cust-1: Example Shop B.V., NL123456782B01
	d.orders.order.Billing = oms.Address{Company: "Example Supplies B.V.", Address1: "Industrieweg 10", City: "Amsterdam", Country: "BE"}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Empty(t, inv.BillTo.VATNumber, "not the customer's VAT number for another company")
	assert.Equal(t, "Example Supplies B.V.", inv.BillTo.Name)
}

// A customer without a company name of its own cannot be told to be the
// order's company: its VAT number is left out.
func TestFromOrder_ACustomerWithoutACompanyNameGivesNoVATNumberToACompanysOrder(t *testing.T) {
	d := orderDeps()
	privateBuyer(d)
	c := d.customers["cust-1"]
	c.VATNumber = "NL123456782B01"
	d.customers["cust-1"] = c
	d.orders.order.Billing = oms.Address{Company: "Example Supplies B.V.", Address1: "Industrieweg 10", City: "Amsterdam"}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Empty(t, inv.BillTo.VATNumber)
}

// The order's own VAT number wins, whatever company the customer is.
func TestFromOrder_TheOrdersVATNumberEvenForAnotherCompany(t *testing.T) {
	d := orderDeps()
	d.orders.order.Billing = oms.Address{Company: "Example Supplies B.V.", City: "Amsterdam", VATNumber: " XX000000004 "}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "XX000000004", inv.BillTo.VATNumber)
}

func TestFromOrder_TheOrdersVATNumberEvenWhenTheCustomersAddressIsUsed(t *testing.T) {
	d := orderDeps()
	privateBuyer(d) // no VAT number of its own
	d.orders.order.Billing = oms.Address{Company: "Example Supplies B.V.", VATNumber: "XX000000002"}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, invoices.BillTo{Name: "Example Supplies B.V.", Address1: "Oude Gracht 2", Postcode: "3511 AA", City: "Utrecht", Country: "NL",
		Email: "anna.billing@example.com", VATNumber: "XX000000002"}, inv.BillTo,
		"the order has no address lines: the customer's whole address; the VAT number is not part of it")
}

func TestFromOrder_AnOrderWithoutACustomerCarriesItsVATNumber(t *testing.T) {
	d := orderDeps()
	d.orders.order.CustomerID = nil
	d.orders.order.Billing = oms.Address{Company: "Example Supplies B.V.", City: "Amsterdam", VATNumber: "XX000000003"}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "XX000000003", inv.BillTo.VATNumber)
}

// A private buyer's stored company name (an employer typed once on an
// order) does not address the invoices of its later orders: an order
// without a billing company is billed to the person (#176).
func TestFromOrder_APrivateCustomersStoredCompanyDoesNotNameAnOrderWithoutOne(t *testing.T) {
	d := orderDeps()
	privateBuyer(d)
	c := d.customers["cust-1"]
	c.CompanyName = "Example Employer B.V."
	d.customers["cust-1"] = c
	d.orders.order.Billing = oms.Address{FirstName: "Anna", LastName: "Bakker", Address1: "Kade 5", City: "Utrecht", Country: "NL"}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "Anna Bakker", inv.BillTo.Name)
	assert.Empty(t, inv.BillTo.Attention)
}

// A customer never typed (read as private) is the same.
func TestFromOrder_AnUntypedCustomersCompanyDoesNotNameAnOrderWithoutOne(t *testing.T) {
	d := orderDeps()
	privateBuyer(d)
	c := d.customers["cust-1"]
	c.Type, c.CompanyName = "", "Example Employer B.V."
	d.customers["cust-1"] = c
	d.orders.order.Billing = oms.Address{FirstName: "Anna", LastName: "Bakker", City: "Utrecht"}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "Anna Bakker", inv.BillTo.Name)
}

// The order's own billing company names it, for a private customer too.
func TestFromOrder_APrivateCustomersOrderWithACompanyIsBilledToIt(t *testing.T) {
	d := orderDeps()
	privateBuyer(d)
	c := d.customers["cust-1"]
	c.CompanyName = "Example Employer B.V."
	d.customers["cust-1"] = c
	d.orders.order.Billing = oms.Address{FirstName: "Anna", LastName: "Bakker", Company: "Example Supplies B.V.", City: "Amsterdam"}

	inv, err := d.service(t).FromOrder(shopCtx(), "order-1")

	require.NoError(t, err)
	assert.Equal(t, "Example Supplies B.V.", inv.BillTo.Name)
	assert.Equal(t, "Anna Bakker", inv.BillTo.Attention)
}
