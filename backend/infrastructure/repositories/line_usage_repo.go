package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// LineUsageRepo counts what a shop's quote, order and invoice lines were
// taxed at and booked to; RLS scopes it to the tenant in ctx.
type LineUsageRepo struct{ db *gorm.DB }

func NewLineUsageRepo(db *gorm.DB) *LineUsageRepo { return &LineUsageRepo{db: db} }

// usedLines is every line of a document made since @since with the VAT
// code it is taxed at (a quote's product line without its own: its SKU's)
// and its category (empty for the sales account). Credit notes are left
// out.
const usedLines = `
WITH lines AS (
    SELECT l.vat_code_id, l.ledger_account_id FROM invoice_lines l
        JOIN invoices d ON d.id = l.invoice_id
        WHERE d.created_at >= @since AND d.credits_invoice_id IS NULL
    UNION ALL
    SELECT COALESCE(l.vat_code_id, s.vat_code_id), l.ledger_account_id FROM quote_lines l
        JOIN quotes d ON d.id = l.quote_id
        LEFT JOIN skus s ON s.id = l.sku_id
        WHERE d.created_at >= @since
    UNION ALL
    SELECT l.vat_code_id, l.ledger_account_id FROM sales_order_line_items l
        JOIN sales_orders d ON d.id = l.sales_order_id
        WHERE d.created_at >= @since
)`

func (r *LineUsageRepo) MostUsed(ctx context.Context, since time.Time, limit int) (appbookkeeping.LineUsage, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return appbookkeeping.LineUsage{}, errors.New("lineUsageRepo: operation called outside a transaction")
	}
	tx = tx.WithContext(ctx)
	args := map[string]any{"since": since, "limit": limit}
	out := appbookkeeping.LineUsage{VATCodeIDs: []string{}, CategoryIDs: []string{}}
	// Only active sales codes can be picked again.
	if err := tx.Raw(usedLines+`
SELECT l.vat_code_id::text FROM lines l
    JOIN vat_codes v ON v.id = l.vat_code_id AND v.kind = 'sales' AND v.active
    GROUP BY l.vat_code_id ORDER BY COUNT(*) DESC, l.vat_code_id LIMIT @limit`, args).Scan(&out.VATCodeIDs).Error; err != nil {
		return appbookkeeping.LineUsage{}, fmt.Errorf("lineUsageRepo.MostUsed: vat codes: %w", err)
	}
	if err := tx.Raw(usedLines+`
SELECT COALESCE(ledger_account_id::text, '') FROM lines
    GROUP BY 1 ORDER BY COUNT(*) DESC, 1 LIMIT @limit`, args).Scan(&out.CategoryIDs).Error; err != nil {
		return appbookkeeping.LineUsage{}, fmt.Errorf("lineUsageRepo.MostUsed: categories: %w", err)
	}
	return out, nil
}
