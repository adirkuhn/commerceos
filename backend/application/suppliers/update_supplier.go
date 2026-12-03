package suppliers

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

type UpdateSupplierInput struct {
	ID                     string
	Name                   string
	Email                  string
	Phone                  string
	Country                string
	LeadTimeDays           *int
	PaymentTermDays        *int
	DefaultLedgerAccountID *string
	Status                 suppliersDomain.SupplierStatus
	Notes                  string
	// Details: nil keeps them; sent, they are normalized and replace them
	// whole.
	Details *suppliersDomain.Details
}

type UpdateSupplierUseCase struct {
	db           *gorm.DB
	supplierRepo suppliersDomain.SupplierRepository
	outbox       eventrecord.Enqueuer
}

func NewUpdateSupplierUseCase(db *gorm.DB, supplierRepo suppliersDomain.SupplierRepository, outbox eventrecord.Enqueuer) *UpdateSupplierUseCase {
	return &UpdateSupplierUseCase{db: db, supplierRepo: supplierRepo, outbox: outbox}
}

func (uc *UpdateSupplierUseCase) Execute(ctx context.Context, in UpdateSupplierInput) (*suppliersDomain.Supplier, error) {
	var supplier suppliersDomain.Supplier
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		existing, err := uc.supplierRepo.FindByID(ctx, in.ID)
		if err != nil {
			return err
		}
		before := *existing
		existing.Name = in.Name
		existing.Email = in.Email
		existing.Phone = in.Phone
		existing.Country = in.Country
		existing.LeadTimeDays = in.LeadTimeDays
		if err := suppliersDomain.CheckPaymentTerm(in.PaymentTermDays); err != nil {
			return err
		}
		existing.PaymentTermDays = in.PaymentTermDays
		existing.DefaultLedgerAccountID = nonEmptyID(in.DefaultLedgerAccountID)
		existing.Status = in.Status
		existing.Notes = in.Notes
		if in.Details != nil {
			existing.Details = in.Details.Normalized()
			if err := existing.Details.Validate(); err != nil {
				return err
			}
		}
		existing.UpdatedAt = time.Now()
		if err := uc.supplierRepo.Update(ctx, existing); err != nil {
			return err
		}
		supplier = *existing
		b, a := before.Details, supplier.Details
		opts := []eventrecord.Option{eventrecord.NewChanges().
			Set("name", before.Name, supplier.Name).
			Set("email", before.Email, supplier.Email).
			Set("phone", before.Phone, supplier.Phone).
			Set("country", before.Country, supplier.Country).
			Set("lead_time_days", before.LeadTimeDays, supplier.LeadTimeDays).
			Set("payment_term_days", before.PaymentTermDays, supplier.PaymentTermDays).
			Set("default_ledger_account_id", before.DefaultLedgerAccountID, supplier.DefaultLedgerAccountID).
			Set("status", string(before.Status), string(supplier.Status)).
			Set("notes", before.Notes, supplier.Notes).
			Set("address_1", b.Address1, a.Address1).
			Set("address_2", b.Address2, a.Address2).
			Set("postcode", b.Postcode, a.Postcode).
			Set("city", b.City, a.City).
			Set("vat_number", b.VATNumber, a.VATNumber).
			Set("kvk_number", b.KVKNumber, a.KVKNumber).
			Set("bic", b.BIC, a.BIC)}
		// A sole trader's IBAN is personal: named, never valued.
		if b.IBAN != a.IBAN {
			opts = append(opts, eventrecord.Data{"changed_fields": []string{"iban"}})
		}
		return eventrecord.Record(ctx, uc.outbox, events.SupplierUpdated, supplier.ID, opts...)
	})
	if err != nil {
		return nil, fmt.Errorf("updateSupplier: %w", err)
	}
	return &supplier, nil
}
