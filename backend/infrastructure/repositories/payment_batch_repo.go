package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/banking"
)

type paymentBatchModel struct {
	ID            string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID      string `gorm:"type:uuid"`
	AccountID     string `gorm:"type:uuid"`
	Method        string
	ExecutionDate time.Time `gorm:"type:date"`
	ExportedAt    *time.Time
	// RevolutDraftID is Revolut's id of the batch's payment draft.
	RevolutDraftID string
	CreatedBy      *string `gorm:"type:uuid"`
	CreatedAt      time.Time
}

func (paymentBatchModel) TableName() string { return "payment_batches" }

type paymentBatchItemModel struct {
	ID                string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID          string `gorm:"type:uuid"`
	BatchID           string `gorm:"type:uuid"`
	DocumentID        string `gorm:"type:uuid"`
	Position          int
	AmountMinor       int64
	CreditorName      string
	CreditorIBAN      string `gorm:"column:creditor_iban"`
	CreditorBIC       string `gorm:"column:creditor_bic"`
	Remittance        string
	CreditorReference string
}

func (paymentBatchItemModel) TableName() string { return "payment_batch_items" }

// itemPaidSQL is what bank payments matched to a batch item came to.
const itemPaidSQL = `COALESCE((SELECT SUM(dp.amount_minor) FROM incoming_document_payments dp
	WHERE dp.payment_batch_item_id = payment_batch_items.id), 0)`

// paymentBatchItemRow is an item with what is paid of it. Its fields are
// spelled out: GORM does not fill an embedded unexported struct.
type paymentBatchItemRow struct {
	ID                string
	BatchID           string
	DocumentID        string
	AmountMinor       int64
	CreditorName      string
	CreditorIBAN      string `gorm:"column:creditor_iban"`
	CreditorBIC       string `gorm:"column:creditor_bic"`
	Remittance        string
	CreditorReference string
	PaidMinor         int64
}

func (r *BankingRepo) CreateBatch(ctx context.Context, b *banking.PaymentBatch) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	method := b.Method
	if method == "" {
		method = banking.MethodSEPA
	}
	m := paymentBatchModel{TenantID: b.TenantID, AccountID: b.AccountID, Method: string(method), ExecutionDate: b.ExecutionDate,
		CreatedBy: b.CreatedBy, CreatedAt: b.CreatedAt}
	if err := tx.Create(&m).Error; err != nil {
		return batchWriteErr("CreateBatch", err)
	}
	b.ID = m.ID
	for i := range b.Items {
		it := &b.Items[i]
		im := paymentBatchItemModel{TenantID: b.TenantID, BatchID: m.ID, DocumentID: it.DocumentID, Position: i, AmountMinor: it.AmountMinor,
			CreditorName: it.CreditorName, CreditorIBAN: it.CreditorIBAN, CreditorBIC: it.CreditorBIC,
			Remittance: it.Remittance, CreditorReference: it.CreditorReference}
		if err := tx.Create(&im).Error; err != nil {
			return batchWriteErr("CreateBatch item", err)
		}
		it.ID, it.BatchID = im.ID, m.ID
	}
	return nil
}

func batchWriteErr(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == "incoming_document_payments_batch_item_fk" {
		return banking.ErrBatchPaid
	}
	return fmt.Errorf("bankingRepo.%s: %w", op, err)
}

func (r *BankingRepo) GetBatch(ctx context.Context, id string) (*banking.PaymentBatch, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m paymentBatchModel
	if err := tx.Where("id = ?", id).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, banking.ErrBatchNotFound
		}
		return nil, fmt.Errorf("bankingRepo.GetBatch: %w", err)
	}
	out, err := r.withItems(tx, []paymentBatchModel{m})
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

func (r *BankingRepo) ListBatches(ctx context.Context) ([]banking.PaymentBatch, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ms []paymentBatchModel
	if err := tx.Order("execution_date DESC, created_at DESC").Limit(bankListMax).Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.ListBatches: %w", err)
	}
	return r.withItems(tx, ms)
}

func (r *BankingRepo) withItems(tx *gorm.DB, ms []paymentBatchModel) ([]banking.PaymentBatch, error) {
	out := make([]banking.PaymentBatch, len(ms))
	if len(ms) == 0 {
		return out, nil
	}
	ids := make([]string, len(ms))
	index := map[string]int{}
	for i, m := range ms {
		ids[i], index[m.ID] = m.ID, i
		out[i] = banking.PaymentBatch{ID: m.ID, TenantID: m.TenantID, AccountID: m.AccountID, Method: banking.BatchMethod(m.Method),
			ExecutionDate: m.ExecutionDate.UTC(), ExportedAt: m.ExportedAt, RevolutDraftID: m.RevolutDraftID, CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt}
	}
	var rows []paymentBatchItemRow
	if err := tx.Table("payment_batch_items").Select("payment_batch_items.*, "+itemPaidSQL+" AS paid_minor").
		Where("batch_id IN ?", ids).Order("batch_id, position").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.batchItems: %w", err)
	}
	for _, row := range rows {
		b := &out[index[row.BatchID]]
		b.Items = append(b.Items, banking.BatchItem{ID: row.ID, BatchID: row.BatchID, DocumentID: row.DocumentID, AmountMinor: row.AmountMinor,
			CreditorName: row.CreditorName, CreditorIBAN: row.CreditorIBAN, CreditorBIC: row.CreditorBIC,
			Remittance: row.Remittance, CreditorReference: row.CreditorReference, PaidMinor: row.PaidMinor})
	}
	return out, nil
}

func (r *BankingRepo) MarkExported(ctx context.Context, id string, at time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Model(&paymentBatchModel{}).Where("id = ? AND exported_at IS NULL", id).Update("exported_at", at).Error; err != nil {
		return fmt.Errorf("bankingRepo.MarkExported: %w", err)
	}
	return nil
}

func (r *BankingRepo) MarkSentToRevolut(ctx context.Context, id, draftID string, at time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&paymentBatchModel{}).Where("id = ? AND method = ? AND exported_at IS NULL", id, banking.MethodRevolut).
		Updates(map[string]any{"exported_at": at, "revolut_draft_id": draftID})
	if res.Error != nil {
		return fmt.Errorf("bankingRepo.MarkSentToRevolut: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrBatchRevolutSent
	}
	return nil
}

func (r *BankingRepo) DeleteBatch(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&paymentBatchModel{})
	if res.Error != nil {
		return batchWriteErr("DeleteBatch", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrBatchNotFound
	}
	return nil
}

func (r *BankingRepo) OpenItems(ctx context.Context, documentIDs []string) ([]banking.OpenBatchItem, error) {
	if documentIDs != nil && len(documentIDs) == 0 {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ItemID        string
		BatchID       string
		DocumentID    string
		Open          int64
		ExecutionDate time.Time
		Exported      bool
		CreditorIBAN  string `gorm:"column:creditor_iban"`
		Method        string
	}
	q := tx.Table("payment_batch_items").Joins("JOIN payment_batches b ON b.id = payment_batch_items.batch_id").
		Select("payment_batch_items.id AS item_id, b.id AS batch_id, payment_batch_items.document_id, " +
			"payment_batch_items.amount_minor - " + itemPaidSQL + " AS open, b.execution_date, b.exported_at IS NOT NULL AS exported, " +
			"payment_batch_items.creditor_iban, b.method").
		Where("payment_batch_items.amount_minor > " + itemPaidSQL)
	if documentIDs != nil {
		q = q.Where("payment_batch_items.document_id IN ?", documentIDs)
	}
	if err := q.Order("b.execution_date, payment_batch_items.position").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.OpenItems: %w", err)
	}
	out := make([]banking.OpenBatchItem, len(rows))
	for i, row := range rows {
		out[i] = banking.OpenBatchItem{ItemID: row.ItemID, BatchID: row.BatchID, DocumentID: row.DocumentID, Open: row.Open,
			ExecutionDate: row.ExecutionDate.UTC(), Exported: row.Exported, CreditorIBAN: row.CreditorIBAN,
			Method: banking.BatchMethod(row.Method)}
	}
	return out, nil
}

func (r *BankingRepo) SupplierBankDetails(ctx context.Context, ids []string) (map[string]banking.SupplierBank, error) {
	out := map[string]banking.SupplierBank{}
	if len(ids) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID   string
		Name string
		IBAN string `gorm:"column:iban"`
		BIC  string `gorm:"column:bic"`
	}
	if err := tx.Table("suppliers").Select("id, name, iban, bic").Where("id IN ?", ids).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.SupplierBankDetails: %w", err)
	}
	for _, row := range rows {
		out[row.ID] = banking.SupplierBank{Name: row.Name, IBAN: row.IBAN, BIC: row.BIC}
	}
	return out, nil
}
