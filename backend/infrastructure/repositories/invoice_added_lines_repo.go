package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// InvoiceAddedLineRepo keeps the order lines added after their invoice was
// issued (invoice_added_lines, #337).
type InvoiceAddedLineRepo struct{}

func NewInvoiceAddedLineRepo() *InvoiceAddedLineRepo { return &InvoiceAddedLineRepo{} }

var _ invoices.AddedLineRepository = (*InvoiceAddedLineRepo)(nil)

type invoiceAddedLineModel struct {
	TenantID     string  `gorm:"column:tenant_id;type:uuid"`
	LineItemID   string  `gorm:"column:line_item_id;type:uuid;primaryKey"`
	SalesOrderID string  `gorm:"column:sales_order_id;type:uuid"`
	InvoiceID    string  `gorm:"column:invoice_id;type:uuid"`
	State        string  `gorm:"column:state"`
	CreditNoteID *string `gorm:"column:credit_note_id;type:uuid"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (invoiceAddedLineModel) TableName() string { return "invoice_added_lines" }

func (m invoiceAddedLineModel) toDomain() invoices.AddedLine {
	return invoices.AddedLine{LineItemID: m.LineItemID, SalesOrderID: m.SalesOrderID, InvoiceID: m.InvoiceID,
		State: invoices.AddedLineState(m.State), CreditNoteID: m.CreditNoteID}
}

func (r *InvoiceAddedLineRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("invoiceAddedLineRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *InvoiceAddedLineRepo) Add(ctx context.Context, l invoices.AddedLine) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	m := invoiceAddedLineModel{TenantID: tenant.IDFromContext(ctx), LineItemID: l.LineItemID, SalesOrderID: l.SalesOrderID,
		InvoiceID: l.InvoiceID, State: string(invoices.AddedLineWaiting)}
	res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&m)
	if res.Error != nil {
		return false, fmt.Errorf("invoiceAddedLineRepo.Add: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}

func (r *InvoiceAddedLineRepo) Waiting(ctx context.Context, invoiceID string) ([]invoices.AddedLine, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []invoiceAddedLineModel
	if err := tx.Where("invoice_id = ? AND state = ?", invoiceID, string(invoices.AddedLineWaiting)).
		Order("created_at, line_item_id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceAddedLineRepo.Waiting: %w", err)
	}
	return addedLines(rows), nil
}

func (r *InvoiceAddedLineRepo) Settle(ctx context.Context, lineItemIDs []string, state invoices.AddedLineState, creditNoteID *string) error {
	if len(lineItemIDs) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Model(&invoiceAddedLineModel{}).Where("line_item_id IN ?", lineItemIDs).
		Updates(map[string]any{"state": string(state), "credit_note_id": creditNoteID, "updated_at": time.Now()}).Error; err != nil {
		return fmt.Errorf("invoiceAddedLineRepo.Settle: %w", err)
	}
	return nil
}

func (r *InvoiceAddedLineRepo) Release(ctx context.Context, creditNoteID string) ([]invoices.AddedLine, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []invoiceAddedLineModel
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("credit_note_id = ?", creditNoteID).
		Order("created_at, line_item_id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceAddedLineRepo.Release: %w", err)
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].LineItemID
		rows[i].State, rows[i].CreditNoteID = string(invoices.AddedLineToInvoice), nil
	}
	if err := r.Settle(ctx, ids, invoices.AddedLineToInvoice, nil); err != nil {
		return nil, fmt.Errorf("invoiceAddedLineRepo.Release: %w", err)
	}
	return addedLines(rows), nil
}

func addedLines(rows []invoiceAddedLineModel) []invoices.AddedLine {
	out := make([]invoices.AddedLine, len(rows))
	for i, m := range rows {
		out[i] = m.toDomain()
	}
	return out
}
