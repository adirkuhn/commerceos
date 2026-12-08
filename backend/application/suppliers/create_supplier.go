package suppliers

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

type CreateSupplierInput struct {
	Name                   string
	Email                  string
	Phone                  string
	Country                string
	LeadTimeDays           *int
	PaymentTermDays        *int
	DefaultLedgerAccountID *string
	Status                 suppliersDomain.SupplierStatus
	Notes                  string
	// Details are normalized before they are checked and saved.
	Details suppliersDomain.Details
	// CreatedAt is when the supplier was first made elsewhere (an import
	// keeps Moneybird's date); now when nil.
	CreatedAt *time.Time
}

type CreateSupplierUseCase struct {
	db           *gorm.DB
	supplierRepo suppliersDomain.SupplierRepository
	outbox       eventrecord.Enqueuer
}

func NewCreateSupplierUseCase(db *gorm.DB, supplierRepo suppliersDomain.SupplierRepository, outbox eventrecord.Enqueuer) *CreateSupplierUseCase {
	return &CreateSupplierUseCase{db: db, supplierRepo: supplierRepo, outbox: outbox}
}

func (uc *CreateSupplierUseCase) Execute(ctx context.Context, in CreateSupplierInput) (*suppliersDomain.Supplier, error) {
	if err := suppliersDomain.CheckPaymentTerm(in.PaymentTermDays); err != nil {
		return nil, fmt.Errorf("createSupplier: %w", err)
	}
	details := in.Details.Normalized()
	if err := details.Validate(); err != nil {
		return nil, fmt.Errorf("createSupplier: %w", err)
	}
	var supplier suppliersDomain.Supplier
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		now := time.Now()
		supplier = suppliersDomain.Supplier{
			TenantID: tenant.IDFromContext(ctx),
			Name:     in.Name, Email: in.Email, Phone: in.Phone, Country: in.Country,
			LeadTimeDays: in.LeadTimeDays, Status: in.Status, Notes: in.Notes, Details: details,
			PaymentTermDays: in.PaymentTermDays, DefaultLedgerAccountID: nonEmptyID(in.DefaultLedgerAccountID),
			CreatedAt: now, UpdatedAt: now,
		}
		if in.CreatedAt != nil {
			supplier.CreatedAt = *in.CreatedAt
		}
		if err := uc.supplierRepo.Create(ctx, &supplier); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.SupplierCreated, supplier.ID,
			eventrecord.Data{"name": supplier.Name, "status": string(supplier.Status)})
	})
	if err != nil {
		return nil, fmt.Errorf("createSupplier: %w", err)
	}
	return &supplier, nil
}

// nonEmptyID is nil for a missing or blank id.
func nonEmptyID(id *string) *string {
	if id == nil || strings.TrimSpace(*id) == "" {
		return nil
	}
	v := strings.TrimSpace(*id)
	return &v
}
