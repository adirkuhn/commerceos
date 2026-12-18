package channels

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/parties"
)

// wooCandidate is a Woo customer (or a Woo order's buyer) as dedupe
// compares it. wooID is 0 for a guest.
func wooCandidate(email, first, last string, billing integrationsDomain.WooAddress, wooID int64) parties.Candidate {
	name := billing.Company
	if name == "" {
		name = strings.TrimSpace(first + " " + last)
	}
	if email == "" {
		email = billing.Email
	}
	c := parties.Candidate{Keys: parties.Keys{Name: name, Email: email, Postcode: billing.Postcode}, Source: parties.SourceWooCommerce}
	if wooID != 0 {
		c.ExternalID = strconv.FormatInt(wooID, 10)
	}
	return c
}

// linkWooCustomer links the customer id, already here from another
// source, to what Woo has for it: it takes the Woo id when it has none,
// and fills its empty fields; a field it has keeps its value. Runs in
// the caller's tenant transaction. Without a company name it takes its
// billing company as one (Customer.FillCompanyNameFromBilling).
func linkWooCustomer(ctx context.Context, repo customersDomain.CustomerRepository, outbox eventrecord.Enqueuer, id string,
	from customersDomain.Customer, source string) error {
	c, err := repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	m := c.MergedWith(from)
	filled := m.FillCompanyNameFromBilling()
	m.DateModified = time.Now()
	if err := repo.Update(ctx, &m); err != nil {
		return err
	}
	m.WooCustomerID = from.WooCustomerID
	if err := recordCustomerLinked(ctx, outbox, m, source); err != nil {
		return err
	}
	if !filled {
		return nil
	}
	return recordCompanyNameFromBilling(ctx, outbox, m, source)
}

// recordCompanyNameFromBilling records customers.customer.updated for a
// customer that took its billing company as company name
// (Customer.FillCompanyNameFromBilling) while imported (source).
func recordCompanyNameFromBilling(ctx context.Context, outbox eventrecord.Enqueuer, c customersDomain.Customer, source string) error {
	return eventrecord.Record(ctx, outbox, events.CustomerUpdated, c.ID,
		eventrecord.NewChanges().Set("company_name", "", c.CompanyName),
		eventrecord.Data{"reason": customersDomain.CompanyNameFromBilling, "source": source})
}
