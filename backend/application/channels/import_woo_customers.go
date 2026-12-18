package channels

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/parties"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// maxCustomerImportPages mirrors maxOrderImportPages -- a real store's
// customer list can be as large as its order history.
const maxCustomerImportPages = 500

type ImportWooCustomersInput struct {
	ConnectionID string
}

type ImportCustomersResult struct {
	Created int
	// Linked counts a Woo customer recognised as a customer already here
	// from another source (same VAT, KVK or IBAN number or email): that
	// customer took its Woo id instead of a second one being created.
	Linked int
	// Skipped counts a Woo customer already linked to a CommerceOS
	// Customer row (WooCustomerID match) -- this use case never updates
	// an existing customer, only creates new ones, so a re-run is a safe
	// no-op.
	Skipped int
	Errors  []string
}

// ImportWooCustomersUseCase pulls every customer account from a
// WooCommerce store into domain/customers.Customer. Always a full scan
// (Woo's customers endpoint has no modified-since filter worth building
// incremental sync around) -- used only by the one-time bootstrap that
// runs alongside a connection's first products import (see
// RunManualWooImportUseCase), not on any recurring schedule. Passwords are
// deliberately never touched: Woo's REST API never exposes password
// hashes to begin with, and this codebase has no local password-checking
// code for an imported hash to be verified against even if it did --
// CommerceOS auth is delegated entirely to lm2.
type ImportWooCustomersUseCase struct {
	db               *gorm.DB
	connRepo         integrationsDomain.ConnectionRepository
	wooFactory       integrationsDomain.WooClientFactory
	encryptionSecret string
	customerRepo     customersDomain.CustomerRepository
	outbox           eventrecord.Enqueuer
	parties          PartyFinder
}

// PartyFinder finds the customers a batch from a source already has here
// from another source (application/parties.Finder).
type PartyFinder = dedupe.Finder[parties.Candidate]

// WithParties links a Woo customer that is a customer already here, from
// another source, instead of creating it again.
func (uc *ImportWooCustomersUseCase) WithParties(f PartyFinder) *ImportWooCustomersUseCase {
	uc.parties = f
	return uc
}

func NewImportWooCustomersUseCase(
	db *gorm.DB,
	connRepo integrationsDomain.ConnectionRepository,
	wooFactory integrationsDomain.WooClientFactory,
	encryptionSecret string,
	customerRepo customersDomain.CustomerRepository,
	outbox eventrecord.Enqueuer,
) *ImportWooCustomersUseCase {
	return &ImportWooCustomersUseCase{
		db: db, connRepo: connRepo, wooFactory: wooFactory,
		encryptionSecret: encryptionSecret, customerRepo: customerRepo,
		outbox: outbox,
	}
}

func (uc *ImportWooCustomersUseCase) Execute(ctx context.Context, in ImportWooCustomersInput) (*ImportCustomersResult, error) {
	var conn integrationsDomain.Connection
	var secret string
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		existing, err := uc.connRepo.FindByID(ctx, in.ConnectionID)
		if err != nil {
			return err
		}
		conn = *existing
		secret, err = crypto.Decrypt(uc.encryptionSecret, conn.ConsumerSecretEncrypted)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("importWooCustomers: %w", err)
	}

	client, err := uc.wooFactory.NewClient(conn.StoreURL.String(), conn.ConsumerKey, secret)
	if err != nil {
		return nil, fmt.Errorf("importWooCustomers: %w: %w", integrationsDomain.ErrWooRequestFailed, err)
	}

	result := ImportCustomersResult{}
	for page := 1; page <= maxCustomerImportPages; page++ {
		customers, err := client.ListCustomers(ctx, page, 50)
		if err != nil {
			return nil, fmt.Errorf("importWooCustomers: %w: %w", integrationsDomain.ErrWooRequestFailed, err)
		}
		if len(customers) == 0 {
			break
		}
		uc.importPage(ctx, customers, &result)
	}
	return &result, nil
}

// importPage takes in one page of Woo customers: those linked before are
// skipped; those that are a customer already here from another source are
// linked to it (one lookup for the page); the rest are created.
func (uc *ImportWooCustomersUseCase) importPage(ctx context.Context, page []integrationsDomain.WooCustomer, result *ImportCustomersResult) {
	pageErr := func(err error) {
		for _, woo := range page {
			result.Errors = append(result.Errors, fmt.Sprintf("woo customer %d: %v", woo.ID, err))
		}
	}
	var fresh []integrationsDomain.WooCustomer
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		for _, woo := range page {
			existing, err := uc.customerRepo.FindByWooCustomerID(ctx, int64(woo.ID))
			if err != nil {
				return err
			}
			if existing != nil {
				result.Skipped++
				continue
			}
			fresh = append(fresh, woo)
		}
		return nil
	})
	if err != nil {
		pageErr(err)
		return
	}
	linked := map[int]string{}
	if uc.parties != nil && len(fresh) > 0 {
		in := make([]parties.Candidate, len(fresh))
		for i, woo := range fresh {
			in[i] = wooCandidate(woo.Email, woo.FirstName, woo.LastName, woo.Billing, int64(woo.ID))
		}
		err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
			ms, err := uc.parties.FindExisting(ctx, in)
			for _, m := range ms {
				linked[m.Index] = m.ID
			}
			return err
		})
		if err != nil {
			// Creating them anyway could store them twice.
			pageErr(err)
			return
		}
	}
	for i, woo := range fresh {
		if id, ok := linked[i]; ok {
			uc.linkOne(ctx, id, woo, result)
			continue
		}
		uc.createOne(ctx, woo, result)
	}
}

func (uc *ImportWooCustomersUseCase) fromWoo(ctx context.Context, woo integrationsDomain.WooCustomer) customersDomain.Customer {
	wooID := int64(woo.ID)
	now := time.Now()
	dateCreated, err := parseWooGMTTime(woo.DateCreated)
	if err != nil {
		dateCreated = now
	}
	dateModified, err := parseWooGMTTime(woo.DateModified)
	if err != nil {
		dateModified = dateCreated
	}
	return customersDomain.Customer{
		TenantID: tenant.IDFromContext(ctx), WooCustomerID: &wooID,
		Email: woo.Email, FirstName: woo.FirstName, LastName: woo.LastName,
		Username: woo.Username, Role: woo.Role,
		Billing: wooAddressToCustomerAddress(woo.Billing), Shipping: wooAddressToCustomerAddress(woo.Shipping),
		AvatarURL:   woo.AvatarURL,
		DateCreated: dateCreated, DateModified: dateModified,
	}
}

func (uc *ImportWooCustomersUseCase) createOne(ctx context.Context, woo integrationsDomain.WooCustomer, result *ImportCustomersResult) {
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		customer := uc.fromWoo(ctx, woo)
		filled := customer.FillCompanyNameFromBilling()
		if err := uc.customerRepo.Create(ctx, &customer); err != nil {
			return err
		}
		if err := recordCustomerImported(ctx, uc.outbox, customer, CustomerImportSourceCustomers); err != nil {
			return err
		}
		if !filled {
			return nil
		}
		return recordCompanyNameFromBilling(ctx, uc.outbox, customer, CustomerImportSourceCustomers)
	})
	if err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("woo customer %d: %v", woo.ID, err))
		return
	}
	result.Created++
}

// linkOne gives the customer already here the Woo customer's id, and its
// empty fields the Woo customer's; a field it has keeps its value.
func (uc *ImportWooCustomersUseCase) linkOne(ctx context.Context, id string, woo integrationsDomain.WooCustomer, result *ImportCustomersResult) {
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		return linkWooCustomer(ctx, uc.customerRepo, uc.outbox, id, uc.fromWoo(ctx, woo), CustomerImportSourceCustomers)
	})
	if err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("woo customer %d: %v", woo.ID, err))
		return
	}
	result.Linked++
}

func wooAddressToCustomerAddress(a integrationsDomain.WooAddress) customersDomain.Address {
	return customersDomain.Address{
		FirstName: a.FirstName, LastName: a.LastName, Company: a.Company,
		Address1: a.Address1, Address2: a.Address2, City: a.City, State: a.State,
		Postcode: a.Postcode, Country: a.Country, Email: a.Email, Phone: a.Phone,
	}
}
