package channels

import (
	"context"
	"errors"
	"github.com/adirkuhn/commerceos/domain/vatnumber"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/parties"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// CustomerVATNumberFromOrder is data.reason of the customers.customer.updated
// recorded when an order's VAT number is copied onto its customer.
const CustomerVATNumberFromOrder = "from_order"

// takesOrderVATNumber tells whether a customer takes the VAT number the
// buyer gave on one of its orders: only a customer without a VAT number
// of its own (one it has is never replaced), and only when the order has
// a billing company and the customer is that company (parties.SameCompany:
// case, spaces, punctuation and legal form aside). A customer without a
// company name takes none: a private buyer ordering for work once would
// otherwise carry that company's number, and another company's number
// would make the customer's invoices business sales under it.
func takesOrderVATNumber(c customersDomain.Customer, billing omsDomain.Address) bool {
	if strings.TrimSpace(billing.VATNumber) == "" || strings.TrimSpace(c.VATNumber) != "" {
		return false
	}
	return parties.SameCompany(c.CompanyName, billing.Company)
}

// copyVATNumberToCustomer copies the VAT number of the order (orderID,
// billing) onto its customer when takesOrderVATNumber says so, and records
// it as customers.customer.updated (changes: vat_number; data: reason
// from_order, sales_order_id). Runs in the caller's tenant transaction.
func (uc *ImportWooOrdersUseCase) copyVATNumberToCustomer(ctx context.Context, orderID string, customerID *string, billing omsDomain.Address) error {
	if customerID == nil || strings.TrimSpace(billing.VATNumber) == "" {
		return nil
	}
	c, err := uc.customerRepo.FindByID(ctx, *customerID)
	if errors.Is(err, customersDomain.ErrCustomerNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !takesOrderVATNumber(*c, billing) {
		return nil
	}
	before := c.VATNumber
	c.VATNumber = vatnumber.Normalize(billing.VATNumber)
	c.DateModified = time.Now()
	if err := uc.customerRepo.Update(ctx, c); err != nil {
		return err
	}
	return eventrecord.Record(ctx, uc.outbox, events.CustomerUpdated, c.ID,
		eventrecord.NewChanges().Set("vat_number", before, c.VATNumber),
		eventrecord.Data{"reason": CustomerVATNumberFromOrder, "sales_order_id": orderID})
}

// resolveOrCreateCustomer finds the customer behind a Woo order -- by their
// linked Woo account when there is one, otherwise by billing email (Woo
// requires a billing email even for guest checkout) -- creating one from
// the order's own billing details when no match exists at all. Without
// this, a named guest-checkout buyer (the overwhelming majority of orders
// on stores that don't require an account) never gets attached to a real
// Customer: no link on the order, no order history or lifetime-spend on
// the Customer page. Must be called with a context already bound to an
// open transaction (see tenant.WithTenant) -- it never opens its own.
// A new customer takes the order's billing company as its company name
// only when the order shows a business (vatNumber, the VAT number given
// on the order): a company typed alone may be a private buyer's employer.
// Its type is never set: marking a customer a company is the shop's call.
func (uc *ImportWooOrdersUseCase) resolveOrCreateCustomer(ctx context.Context, wo integrationsDomain.WooOrder, vatNumber string) (*string, error) {
	var wooCustomerID *int64
	switch {
	case wo.CustomerID != 0:
		id := int64(wo.CustomerID)
		wooCustomerID = &id
		c, err := uc.customerRepo.FindByWooCustomerID(ctx, id)
		if err != nil {
			return nil, err
		}
		if c != nil {
			return &c.ID, nil
		}
	case wo.Billing.Email != "":
		// Nothing unique guards a guest's email: an import of the same
		// buyer at the same moment (the schedule and an on-demand fetch,
		// #384) waits here until this one's customer is committed.
		if uc.emailLock != nil {
			if err := uc.emailLock.LockEmail(ctx, wo.Billing.Email); err != nil {
				return nil, err
			}
		}
		c, err := uc.customerRepo.FindByEmail(ctx, wo.Billing.Email)
		if err != nil {
			return nil, err
		}
		if c != nil {
			return &c.ID, nil
		}
	default:
		// No Woo account and no billing email -- nothing to key a customer
		// off of. Leave the order unlinked, same as before this fix.
		return nil, nil
	}

	// A buyer that is a customer already here from another source (same
	// VAT, KVK or IBAN number or email) is linked to it, not created.
	if uc.parties != nil {
		var wooID int64
		if wooCustomerID != nil {
			wooID = *wooCustomerID
		}
		ms, err := uc.parties.FindExisting(ctx, []parties.Candidate{
			wooCandidate(wo.Billing.Email, wo.Billing.FirstName, wo.Billing.LastName, wo.Billing, wooID)})
		if err != nil {
			return nil, err
		}
		if len(ms) == 1 {
			if wooCustomerID != nil {
				from := customersDomain.Customer{WooCustomerID: wooCustomerID}
				if err := linkWooCustomer(ctx, uc.customerRepo, uc.outbox, ms[0].ID, from, CustomerImportSourceOrders); err != nil {
					return nil, err
				}
			}
			return &ms[0].ID, nil
		}
	}

	now := time.Now()
	customer := customersDomain.Customer{
		TenantID: tenant.IDFromContext(ctx), WooCustomerID: wooCustomerID,
		Email: wo.Billing.Email, FirstName: wo.Billing.FirstName, LastName: wo.Billing.LastName,
		Billing: wooAddressToCustomerAddress(wo.Billing), Shipping: wooAddressToCustomerAddress(wo.Shipping),
		DateCreated: now, DateModified: now,
	}
	filled := strings.TrimSpace(vatNumber) != "" && customer.FillCompanyNameFromBilling()
	if err := uc.customerRepo.Create(ctx, &customer); err != nil {
		return nil, err
	}
	if err := recordCustomerImported(ctx, uc.outbox, customer, CustomerImportSourceOrders); err != nil {
		return nil, err
	}
	if filled {
		if err := recordCompanyNameFromBilling(ctx, uc.outbox, customer, CustomerImportSourceOrders); err != nil {
			return nil, err
		}
	}
	return &customer.ID, nil
}

func wooAddressToOMS(a integrationsDomain.WooAddress) omsDomain.Address {
	return omsDomain.Address{
		FirstName: a.FirstName, LastName: a.LastName, Company: a.Company,
		Address1: a.Address1, Address2: a.Address2, City: a.City, State: a.State,
		Postcode: a.Postcode, Country: a.Country, Email: a.Email, Phone: a.Phone,
	}
}

// wooBillingToOMS is the order's billing details: its billing address,
// with the buyer's VAT number read from the order's meta (keys: the
// connection's, see Connection.VATNumberMetaKeys).
func wooBillingToOMS(wo integrationsDomain.WooOrder, vatNumberMetaKeys []string) omsDomain.Address {
	billing := wooAddressToOMS(wo.Billing)
	billing.VATNumber = integrationsDomain.WooVATNumber(wo.MetaData, vatNumberMetaKeys)
	return billing
}
