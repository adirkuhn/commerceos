package suppliers

import "time"

type SupplierStatus string

const (
	SupplierStatusActive   SupplierStatus = "active"
	SupplierStatusInactive SupplierStatus = "inactive"
)

type Supplier struct {
	ID       string
	TenantID string
	Name     string
	Email    string
	Phone    string
	Country  string
	// LeadTimeDays is nil when unknown/not yet negotiated with this supplier.
	LeadTimeDays *int
	// PaymentTermDays is how long the supplier gives to pay: an incoming
	// document without a due date is due that many days after its date.
	PaymentTermDays *int
	// DefaultLedgerAccountID is the cost category its documents' lines get
	// when nothing else says.
	DefaultLedgerAccountID *string
	Status                 SupplierStatus
	Notes                  string
	Details                Details
	CreatedAt              time.Time
	UpdatedAt              time.Time
}
