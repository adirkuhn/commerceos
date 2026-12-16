package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	appsetup "github.com/adirkuhn/commerceos/application/setup"
	"github.com/adirkuhn/commerceos/domain/setup"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// SetupRepo reads the shop's state for the set-up checklist in one query
// and keeps whether the checklist is hidden (application/setup). It runs
// in the caller's tenant transaction.
type SetupRepo struct{}

func NewSetupRepo() *SetupRepo { return &SetupRepo{} }

var _ appsetup.Store = (*SetupRepo)(nil)

func (r *SetupRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("setupRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

type setupFactsRow struct {
	EmailStatus      *string
	Layouts          int
	LayoutLogo       bool
	Chart            bool
	Bookkeeping      bool
	BankAccounts     int
	BankFed          bool
	WorkflowReviewed bool
	UnmappedMethods  int
	DismissedAt      *time.Time
}

// setupFactsQuery: every check is an EXISTS or a count on an indexed
// tenant column; the payment methods count reads the last 30 days of
// orders along sales_orders_tenant_occurred_idx. The email connection counts when it is not disconnected;
// a connected one wins over one in error.
const setupFactsQuery = `
SELECT
  (SELECT status FROM integration_connections
     WHERE tenant_id = @t AND provider = 'email' AND status <> 'disconnected'
     ORDER BY (status = 'connected') DESC, updated_at DESC LIMIT 1)                       AS email_status,
  (SELECT count(*) FROM document_layouts WHERE tenant_id = @t)                             AS layouts,
  EXISTS (SELECT 1 FROM document_layouts WHERE tenant_id = @t AND logo_data IS NOT NULL)   AS layout_logo,
  EXISTS (SELECT 1 FROM chart_setups WHERE tenant_id = @t)                                 AS chart,
  EXISTS (SELECT 1 FROM bookkeeping_settings WHERE tenant_id = @t)                         AS bookkeeping,
  (SELECT count(*) FROM financial_accounts WHERE tenant_id = @t AND kind = 'bank' AND active) AS bank_accounts,
  EXISTS (SELECT 1 FROM financial_accounts fa
     WHERE fa.tenant_id = @t AND fa.kind = 'bank'
       AND (EXISTS (SELECT 1 FROM bank_imports bi WHERE bi.tenant_id = @t AND bi.account_id = fa.id)
         OR EXISTS (SELECT 1 FROM bank_connection_accounts bc WHERE bc.tenant_id = @t AND bc.account_id = fa.id))) AS bank_fed,
  EXISTS (SELECT 1 FROM invoice_workflows WHERE tenant_id = @t AND updated_at > created_at) AS workflow_reviewed,
  (SELECT count(*) FROM (
     SELECT DISTINCT o.origin, lower(so.payment_method)
     FROM sales_orders so
     JOIN sales_order_origins o ON o.tenant_id = so.tenant_id AND o.sales_order_id = so.id
     WHERE so.tenant_id = @t AND so.occurred_at >= now() - interval '30 days' AND so.payment_method <> ''
       AND NOT EXISTS (SELECT 1 FROM payment_methods p
         WHERE p.tenant_id = @t AND p.channel = o.origin AND lower(p.code) = lower(so.payment_method)
           AND (p.account_id IS NOT NULL OR p.not_paid_at_checkout))) unmapped)                AS unmapped_methods,
  (SELECT dismissed_at FROM setup_checklist_dismissals WHERE tenant_id = @t)               AS dismissed_at`

// Read fills the checklist facts the settings do not hold.
func (r *SetupRepo) Read(ctx context.Context) (setup.Facts, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return setup.Facts{}, err
	}
	var row setupFactsRow
	if err := tx.Raw(setupFactsQuery, map[string]any{"t": tenant.IDFromContext(ctx)}).Scan(&row).Error; err != nil {
		return setup.Facts{}, fmt.Errorf("setupRepo.Read: %w", err)
	}
	f := setup.Facts{
		Layouts: row.Layouts, LayoutLogo: row.LayoutLogo, Chart: row.Chart, BookkeepingConfirmed: row.Bookkeeping,
		BankAccounts: row.BankAccounts, BankFed: row.BankFed, WorkflowReviewed: row.WorkflowReviewed,
		UnmappedMethods: row.UnmappedMethods,
	}
	if row.DismissedAt != nil {
		at := row.DismissedAt.UTC()
		f.DismissedAt = &at
	}
	if row.EmailStatus != nil {
		f.Email = setup.EmailFailing
		if *row.EmailStatus == "connected" {
			f.Email = setup.EmailConnected
		}
	}
	return f, nil
}

// SetDismissed hides the checklist; hiding it again keeps the first time.
func (r *SetupRepo) SetDismissed(ctx context.Context, at time.Time, by string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	// A caller without a user id (a super admin acting for the shop) is
	// kept as unknown rather than refused.
	var who any
	if _, err := uuid.Parse(by); err == nil {
		who = by
	}
	if err := tx.Exec(`INSERT INTO setup_checklist_dismissals (tenant_id, dismissed_at, dismissed_by) VALUES (?, ?, ?)
		ON CONFLICT (tenant_id) DO NOTHING`, tenant.IDFromContext(ctx), at, who).Error; err != nil {
		return fmt.Errorf("setupRepo.SetDismissed: %w", err)
	}
	return nil
}

// ClearDismissed shows the checklist again.
func (r *SetupRepo) ClearDismissed(ctx context.Context) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`DELETE FROM setup_checklist_dismissals WHERE tenant_id = ?`, tenant.IDFromContext(ctx)).Error; err != nil {
		return fmt.Errorf("setupRepo.ClearDismissed: %w", err)
	}
	return nil
}
