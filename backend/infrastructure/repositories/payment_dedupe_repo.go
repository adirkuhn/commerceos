package repositories

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
)

// PaymentDedupeRepo finds and removes payments recorded twice on sales
// invoices and incoming documents (domain/paydedupe Store); the ids
// sources gave payments live in external_refs, as every record's do.
type PaymentDedupeRepo struct {
	*PartyRepo
}

func NewPaymentDedupeRepo(db *gorm.DB) *PaymentDedupeRepo {
	return &PaymentDedupeRepo{PartyRepo: NewPartyRepo(db)}
}

var _ paydedupe.Store = (*PaymentDedupeRepo)(nil)

// paymentTables are each kind's payments table and its document column.
var paymentTables = map[paydedupe.Kind][2]string{
	paydedupe.OnInvoice:  {"invoice_payments", "invoice_id"},
	paydedupe.OnIncoming: {"incoming_document_payments", "document_id"},
}

// RefsOf maps each of ids (of entity) to its refs.
func (r *PaymentDedupeRepo) RefsOf(ctx context.Context, entity string, ids []string) (map[string][]dedupe.Ref, error) {
	out := map[string][]dedupe.Ref{}
	if len(ids) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []externalRefModel
	if err := tx.Where("entity = ? AND entity_id IN ?", entity, ids).Order("created_at, source, external_id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("paymentDedupeRepo.RefsOf: %w", err)
	}
	for _, row := range rows {
		out[row.EntityID] = append(out[row.EntityID], dedupe.Ref{Entity: row.Entity, EntityID: row.EntityID, Source: row.Source,
			ConnectionID: row.ConnectionID, ExternalID: row.ExternalID})
	}
	return out, nil
}

// Suspects pairs a kind's payments by document through the (document,
// paid_on) index: the same amount, at most the window apart, not each
// matched with its own bank transaction. The newest first.
func (r *PaymentDedupeRepo) Suspects(ctx context.Context, kind paydedupe.Kind, limit int) ([]string, error) {
	t, ok := paymentTables[kind]
	if !ok {
		return nil, fmt.Errorf("paymentDedupeRepo.Suspects: unknown kind %q", kind)
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	q := fmt.Sprintf(`SELECT d FROM (
		SELECT a.%[2]s AS d, max(a.paid_on) AS last FROM %[1]s a
		JOIN %[1]s b ON b.%[2]s = a.%[2]s AND b.id > a.id AND b.amount_minor = a.amount_minor
			AND b.paid_on BETWEEN a.paid_on - ?::int AND a.paid_on + ?::int
			AND (a.bank_transaction_id IS NULL OR b.bank_transaction_id IS NULL)
		GROUP BY a.%[2]s) s
		ORDER BY last DESC, d LIMIT ?`, t[0], t[1])
	if err := tx.Raw(q, paydedupe.WindowDays, paydedupe.WindowDays, limit).Scan(&ids).Error; err != nil {
		return nil, fmt.Errorf("paymentDedupeRepo.Suspects: %w", err)
	}
	return ids, nil
}

// Remove moves dropID's refs onto keepID (a ref keepID has from the same
// source stays where it is) and deletes dropID. On an incoming document
// a supplier payment batch item moves too, when both are matched with
// one bank transaction and keepID has none.
func (r *PaymentDedupeRepo) Remove(ctx context.Context, kind paydedupe.Kind, keepID, dropID string) error {
	t, ok := paymentTables[kind]
	if !ok {
		return fmt.Errorf("paymentDedupeRepo.Remove: unknown kind %q", kind)
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	args := map[string]any{"keep": keepID, "drop": dropID, "entity": kind.Entity()}
	stmts := []string{
		`UPDATE external_refs SET entity_id = @keep WHERE entity = @entity AND entity_id = @drop`,
	}
	if kind == paydedupe.OnIncoming {
		stmts = append(stmts, `UPDATE incoming_document_payments k SET payment_batch_item_id = d.payment_batch_item_id
			FROM incoming_document_payments d
			WHERE k.id = @keep AND d.id = @drop AND k.payment_batch_item_id IS NULL
				AND k.bank_transaction_id IS NOT NULL AND k.bank_transaction_id = d.bank_transaction_id`)
	}
	if kind == paydedupe.OnInvoice {
		// The order refund drop recorded paid back is recorded by keep
		// now, unless keep records one of its own (#295).
		stmts = append(stmts, `UPDATE sales_order_refunds SET invoice_payment_id = @keep
			WHERE invoice_payment_id = @drop
			  AND NOT EXISTS (SELECT 1 FROM sales_order_refunds o WHERE o.invoice_payment_id = @keep)`)
	}
	stmts = append(stmts, `DELETE FROM `+t[0]+` WHERE id = @drop`)
	for _, q := range stmts {
		if err := tx.Exec(q, args).Error; err != nil {
			return fmt.Errorf("paymentDedupeRepo.Remove: %w", err)
		}
	}
	return nil
}

// BookedOn reads the dates of the entries, not reversed, the sources
// (type:id) posted.
func (r *PaymentDedupeRepo) BookedOn(ctx context.Context, sources []string) ([]time.Time, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	return bookedOn(tx, "paymentDedupeRepo.BookedOn", sources)
}
