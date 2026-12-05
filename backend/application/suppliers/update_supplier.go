package suppliers

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/internal/patch"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// UpdateSupplierInput is a partial update: a field left unset keeps the
// saved value. LeadTimeDays, PaymentTermDays and DefaultLedgerAccountID
// are cleared by setting them to nil; Details, when set, replace the
// details as a whole.
type UpdateSupplierInput struct {
	ID                     string
	Name                   patch.Field[string]
	Email                  patch.Field[string]
	Phone                  patch.Field[string]
	Country                patch.Field[string]
	LeadTimeDays           patch.Field[*int]
	PaymentTermDays        patch.Field[*int]
	DefaultLedgerAccountID patch.Field[*string]
	Status                 patch.Field[suppliersDomain.SupplierStatus]
	Notes                  patch.Field[string]
	Details                patch.Field[suppliersDomain.Details]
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
		in.Name.Apply(&existing.Name)
		in.Email.Apply(&existing.Email)
		in.Phone.Apply(&existing.Phone)
		in.Country.Apply(&existing.Country)
		in.LeadTimeDays.Apply(&existing.LeadTimeDays)
		if in.PaymentTermDays.Set {
			if err := suppliersDomain.CheckPaymentTerm(in.PaymentTermDays.Value); err != nil {
				return err
			}
			existing.PaymentTermDays = in.PaymentTermDays.Value
		}
		if in.DefaultLedgerAccountID.Set {
			existing.DefaultLedgerAccountID = nonEmptyID(in.DefaultLedgerAccountID.Value)
		}
		in.Status.Apply(&existing.Status)
		in.Notes.Apply(&existing.Notes)
		if in.Details.Set {
			existing.Details = in.Details.Value.Normalized()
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
