package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type incomingDocumentModel struct {
	ID                string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID          string `gorm:"type:uuid"`
	Kind              string
	Status            string
	SupplierID        *string `gorm:"type:uuid"`
	Reference         string
	CorrectsReference string
	DocumentDate      *time.Time `gorm:"type:date"`
	DueDate           *time.Time `gorm:"type:date"`
	Currency          string
	FXRateMicros      *int64 `gorm:"column:fx_rate_micros"`
	PricesIncludeTax  bool
	Notes             string
	ReceivingRecordID *string `gorm:"type:uuid"`
	BookingID         *string `gorm:"type:uuid"`
	EmailID           *string `gorm:"type:uuid"`
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func (incomingDocumentModel) TableName() string { return "incoming_documents" }

type incomingEmailModel struct {
	ID         string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID   string `gorm:"type:uuid"`
	MessageKey string
	Sender     string
	Subject    string
	ReceivedAt *time.Time
	CreatedAt  time.Time
}

func (incomingEmailModel) TableName() string { return "incoming_emails" }

type incomingLineModel struct {
	ID             string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID       string `gorm:"type:uuid"`
	DocumentID     string `gorm:"type:uuid"`
	Position       int
	Description    string
	QuantityMilli  int64
	UnitPriceMinor int64
	// UnitPriceFractionE4 is the price below the cent (incoming.Line).
	UnitPriceFractionE4 int64   `gorm:"column:unit_price_fraction_e4"`
	VATCodeID           *string `gorm:"column:vat_code_id;type:uuid"`
	VATRateBasisPoints  int     `gorm:"column:vat_rate_basis_points"`
	LedgerAccountID     *string `gorm:"type:uuid"`
	// SelfAssessed is read from the line's VAT code, never written.
	SelfAssessed bool `gorm:"->;column:self_assessed"`
}

func (incomingLineModel) TableName() string { return "incoming_document_lines" }

// selfAssessedSQL says whether a line's VAT code (alias vc) reports to a
// self-assessed box; the boxes are constants, not input.
func selfAssessedSQL() string {
	quoted := make([]string, len(vatreturn.SelfAssessedBoxes))
	for i, b := range vatreturn.SelfAssessedBoxes {
		quoted[i] = "'" + string(b) + "'"
	}
	return "COALESCE(jsonb_exists_any(vc.boxes, ARRAY[" + strings.Join(quoted, ",") + "]), false) AS self_assessed"
}

type incomingPaymentModel struct {
	ID                 string    `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID           string    `gorm:"type:uuid"`
	DocumentID         string    `gorm:"type:uuid"`
	PaidOn             time.Time `gorm:"type:date"`
	AmountMinor        int64
	Note               string
	BankTransactionID  *string `gorm:"type:uuid"`
	BankLink           string
	PaymentBatchItemID *string `gorm:"type:uuid"`
	LedgerAccountID    *string `gorm:"type:uuid"`
	CreatedAt          time.Time
}

func (incomingPaymentModel) TableName() string { return "incoming_document_payments" }

type incomingAttachmentModel struct {
	ID          string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID    string `gorm:"type:uuid"`
	DocumentID  string `gorm:"type:uuid"`
	FileName    string
	ContentType string
	SizeBytes   int64
	SHA256      string `gorm:"column:sha256"`
	URL         string `gorm:"column:url"`
	CreatedAt   time.Time
}

func (incomingAttachmentModel) TableName() string { return "incoming_document_attachments" }

// IncomingDocumentRepo stores incoming.Document; RLS scopes it to the
// tenant in ctx.
type IncomingDocumentRepo struct{ db *gorm.DB }

func NewIncomingDocumentRepo(db *gorm.DB) *IncomingDocumentRepo { return &IncomingDocumentRepo{db: db} }

// listLimit bounds one list; the newest come first.
const incomingListLimit = 500

func (r *IncomingDocumentRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("incomingDocumentRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *IncomingDocumentRepo) Create(ctx context.Context, d *incoming.Document) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := incomingToModel(d)
	if err := tx.Create(&m).Error; err != nil {
		return incomingConstraintError("create", err)
	}
	d.ID = m.ID
	return r.saveLines(tx, d)
}

func (r *IncomingDocumentRepo) Update(ctx context.Context, d *incoming.Document) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := incomingToModel(d)
	res := tx.Model(&incomingDocumentModel{}).Where("id = ?", d.ID).Select("*").Omit("id", "tenant_id", "created_at", "receiving_record_id", "email_id").Updates(&m)
	if res.Error != nil {
		return incomingConstraintError("update", res.Error)
	}
	if res.RowsAffected == 0 {
		return incoming.ErrNotFound
	}
	if err := tx.Where("document_id = ?", d.ID).Delete(&incomingLineModel{}).Error; err != nil {
		return fmt.Errorf("incomingDocumentRepo.Update lines: %w", err)
	}
	return r.saveLines(tx, d)
}

func (r *IncomingDocumentRepo) saveLines(tx *gorm.DB, d *incoming.Document) error {
	if len(d.Lines) == 0 {
		return nil
	}
	rows := make([]incomingLineModel, len(d.Lines))
	for i, l := range d.Lines {
		rows[i] = incomingLineModel{
			TenantID: d.TenantID, DocumentID: d.ID, Position: i, Description: l.Description,
			QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, UnitPriceFractionE4: l.UnitPriceFractionE4, VATCodeID: l.VATCodeID,
			VATRateBasisPoints: l.VATRateBasisPoints, LedgerAccountID: l.LedgerAccountID,
		}
	}
	if err := tx.Create(&rows).Error; err != nil {
		return incomingConstraintError("save lines", err)
	}
	for i := range rows {
		d.Lines[i].ID, d.Lines[i].Position = rows[i].ID, i
	}
	return nil
}

// Held refuses taking the document out of the books while fixed assets
// made from it or a payment batch item hang on it.
func (r *IncomingDocumentRepo) Held(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	return held(tx, id)
}

func held(tx *gorm.DB, id string) error {
	for _, h := range []struct {
		q   string
		err error
	}{
		{`SELECT EXISTS (SELECT 1 FROM fixed_assets WHERE incoming_document_id = ? AND deleted_at IS NULL)`, incoming.ErrUnbookHasAssets},
		{`SELECT EXISTS (SELECT 1 FROM payment_batch_items WHERE document_id = ?)`, incoming.ErrUnbookInBatch},
	} {
		var yes bool
		if err := tx.Raw(h.q, id).Scan(&yes).Error; err != nil {
			return fmt.Errorf("incomingDocumentRepo.Held: %w", err)
		}
		if yes {
			return h.err
		}
	}
	return nil
}

func (r *IncomingDocumentRepo) Delete(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := held(tx, id); err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&incomingDocumentModel{})
	if res.Error != nil {
		return fmt.Errorf("incomingDocumentRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return incoming.ErrNotFound
	}
	return nil
}

func (r *IncomingDocumentRepo) Get(ctx context.Context, id string) (*incoming.Document, error) {
	return r.findOne(ctx, "id = ?", id)
}

func (r *IncomingDocumentRepo) FindByReceivingRecord(ctx context.Context, receivingRecordID string) (*incoming.Document, error) {
	return r.findOne(ctx, "receiving_record_id = ?", receivingRecordID)
}

func (r *IncomingDocumentRepo) findOne(ctx context.Context, where string, arg string) (*incoming.Document, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []incomingDocumentModel
	if err := tx.Where(where, arg).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("incomingDocumentRepo.find: %w", err)
	}
	if len(rows) == 0 {
		return nil, incoming.ErrNotFound
	}
	out, err := r.load(tx, rows)
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

func (r *IncomingDocumentRepo) List(ctx context.Context, f incoming.Filter) ([]incoming.Document, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := ownTenant(ctx, tx.Model(&incomingDocumentModel{}))
	if f.Kind != "" {
		q = q.Where("kind = ?", string(f.Kind))
	}
	if f.Status != "" {
		q = q.Where("status = ?", string(f.Status))
	}
	if f.SupplierID != "" {
		q = q.Where("supplier_id = ?", f.SupplierID)
	}
	if f.From != nil {
		q = q.Where("COALESCE(document_date, created_at::date) >= ?", f.From.Format(time.DateOnly))
	}
	if f.To != nil {
		q = q.Where("COALESCE(document_date, created_at::date) <= ?", f.To.Format(time.DateOnly))
	}
	if s := strings.TrimSpace(f.Query); s != "" {
		like := "%" + escapeLike(s) + "%"
		q = q.Where(`reference ILIKE ? OR corrects_reference ILIKE ? OR notes ILIKE ?
			OR supplier_id IN (SELECT id FROM suppliers WHERE name ILIKE ?)
			OR id IN (SELECT document_id FROM incoming_document_attachments WHERE file_name ILIKE ?)
			OR id IN (SELECT document_id FROM incoming_document_lines WHERE description ILIKE ?)`, like, like, like, like, like, like)
	}
	switch {
	case f.Limit > 0 && (f.Unlimited || f.Limit < incomingListLimit):
		q = q.Limit(f.Limit)
	case !f.Unlimited:
		q = q.Limit(incomingListLimit)
	}
	var rows []incomingDocumentModel
	if err := q.Order("document_date DESC NULLS FIRST, created_at DESC, id DESC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("incomingDocumentRepo.List: %w", err)
	}
	return r.load(tx, rows)
}

func (r *IncomingDocumentRepo) Candidates(ctx context.Context, d incoming.Document) ([]incoming.Document, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	hashes := make([]string, 0, len(d.Attachments))
	for _, a := range d.Attachments {
		if a.SHA256 != "" {
			hashes = append(hashes, a.SHA256)
		}
	}
	q := tx.Model(&incomingDocumentModel{}).Where("id <> ?", nonEmptyID(d.ID))
	switch {
	case d.SupplierID != nil && len(hashes) > 0:
		q = q.Where("supplier_id = ? OR id IN (?) OR receiving_record_id IN (?)", *d.SupplierID, sameFile(tx, hashes), sameReceivingFile(tx, hashes))
	case d.SupplierID != nil:
		q = q.Where("supplier_id = ?", *d.SupplierID)
	case len(hashes) > 0:
		q = q.Where("id IN (?) OR receiving_record_id IN (?)", sameFile(tx, hashes), sameReceivingFile(tx, hashes))
	default:
		return nil, nil
	}
	var rows []incomingDocumentModel
	if err := q.Order("created_at DESC").Limit(incomingListLimit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("incomingDocumentRepo.Candidates: %w", err)
	}
	return r.load(tx, rows)
}

// Shared counts the documents holding each file, their own or their
// purchase order receiving's, in one query (sha256 and content hash
// indexes).
func (r *IncomingDocumentRepo) Shared(ctx context.Context, files []string) (incoming.Shared, error) {
	out := incoming.Shared{}
	if len(files) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		SHA256 string
		N      int
	}
	if err := tx.Raw(`SELECT sha256, count(DISTINCT document_id) AS n FROM (
			SELECT document_id, sha256 FROM incoming_document_attachments WHERE sha256 IN ?
			UNION ALL
			SELECT d.id, r.content_hash FROM receiving_records r JOIN incoming_documents d ON d.receiving_record_id = r.id
			WHERE r.content_hash IN ?
		) f GROUP BY sha256`, files, files).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("incomingDocumentRepo.Shared: %w", err)
	}
	for _, x := range rows {
		out[x.SHA256] = x.N
	}
	return out, nil
}

func sameFile(tx *gorm.DB, hashes []string) *gorm.DB {
	return tx.Session(&gorm.Session{NewDB: true}).Model(&incomingAttachmentModel{}).Select("document_id").Where("sha256 IN ?", hashes)
}

func sameReceivingFile(tx *gorm.DB, hashes []string) *gorm.DB {
	return tx.Session(&gorm.Session{NewDB: true}).Table("receiving_records").Select("id").Where("content_hash IN ?", hashes)
}

// nonEmptyID keeps "id <> ?" valid for a document not saved yet.
func nonEmptyID(id string) string {
	if id == "" {
		return "00000000-0000-0000-0000-000000000000"
	}
	return id
}

func (r *IncomingDocumentRepo) AddPayment(ctx context.Context, p *incoming.Payment) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := incomingPaymentModel{DocumentID: p.DocumentID, PaidOn: p.PaidOn, AmountMinor: p.AmountMinor, Note: p.Note, BankTransactionID: p.BankTransactionID, BankLink: p.BankLink, PaymentBatchItemID: p.BatchItemID, LedgerAccountID: p.LedgerAccountID, CreatedAt: p.CreatedAt}
	if err := tx.Raw("SELECT tenant_id FROM incoming_documents WHERE id = ?", p.DocumentID).Scan(&m.TenantID).Error; err != nil {
		return fmt.Errorf("incomingDocumentRepo.AddPayment: %w", err)
	}
	if m.TenantID == "" {
		return incoming.ErrNotFound
	}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("incomingDocumentRepo.AddPayment: %w", err)
	}
	p.ID = m.ID
	return nil
}

// BookPayment saves how a payment is booked: its bank transaction (and
// how it was matched) or the account it was paid from.
func (r *IncomingDocumentRepo) BookPayment(ctx context.Context, p incoming.Payment) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&incomingPaymentModel{}).Where("id = ? AND document_id = ?", p.ID, p.DocumentID).
		Updates(map[string]any{"bank_transaction_id": p.BankTransactionID, "bank_link": p.BankLink, "ledger_account_id": p.LedgerAccountID})
	if res.Error != nil {
		return fmt.Errorf("incomingDocumentRepo.BookPayment: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return incoming.ErrPaymentNotFound
	}
	return nil
}

func (r *IncomingDocumentRepo) DeletePayment(ctx context.Context, documentID, paymentID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ? AND document_id = ?", paymentID, documentID).Delete(&incomingPaymentModel{})
	if res.Error != nil {
		return fmt.Errorf("incomingDocumentRepo.DeletePayment: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return incoming.ErrPaymentNotFound
	}
	return nil
}

func (r *IncomingDocumentRepo) AddAttachment(ctx context.Context, a *incoming.Attachment) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := incomingAttachmentModel{DocumentID: a.DocumentID, FileName: a.FileName, ContentType: a.ContentType, SizeBytes: a.SizeBytes, SHA256: a.SHA256, URL: a.URL, CreatedAt: a.CreatedAt}
	if err := tx.Raw("SELECT tenant_id FROM incoming_documents WHERE id = ?", a.DocumentID).Scan(&m.TenantID).Error; err != nil {
		return fmt.Errorf("incomingDocumentRepo.AddAttachment: %w", err)
	}
	if m.TenantID == "" {
		return incoming.ErrNotFound
	}
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("incomingDocumentRepo.AddAttachment: %w", err)
	}
	a.ID = m.ID
	return nil
}

func (r *IncomingDocumentRepo) DeleteAttachment(ctx context.Context, documentID, attachmentID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ? AND document_id = ?", attachmentID, documentID).Delete(&incomingAttachmentModel{})
	if res.Error != nil {
		return fmt.Errorf("incomingDocumentRepo.DeleteAttachment: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return incoming.ErrAttachmentNotFound
	}
	return nil
}

// load reads the documents' lines, payments, files, supplier names and
// purchase orders, in the rows' order.
func (r *IncomingDocumentRepo) load(tx *gorm.DB, rows []incomingDocumentModel) ([]incoming.Document, error) {
	if len(rows) == 0 {
		return []incoming.Document{}, nil
	}
	ids := make([]string, len(rows))
	var supplierIDs, receivingIDs, emailIDs []string
	for i, m := range rows {
		ids[i] = m.ID
		if m.EmailID != nil {
			emailIDs = append(emailIDs, *m.EmailID)
		}
		if m.SupplierID != nil {
			supplierIDs = append(supplierIDs, *m.SupplierID)
		}
		if m.ReceivingRecordID != nil {
			receivingIDs = append(receivingIDs, *m.ReceivingRecordID)
		}
	}
	var lines []incomingLineModel
	if err := tx.Table("incoming_document_lines AS l").Select("l.*, "+selfAssessedSQL()).
		Joins("LEFT JOIN vat_codes vc ON vc.id = l.vat_code_id").
		Where("l.document_id IN ?", ids).Order("l.position").Find(&lines).Error; err != nil {
		return nil, fmt.Errorf("incomingDocumentRepo lines: %w", err)
	}
	var pays []incomingPaymentModel
	if err := tx.Where("document_id IN ?", ids).Order("paid_on, created_at").Find(&pays).Error; err != nil {
		return nil, fmt.Errorf("incomingDocumentRepo payments: %w", err)
	}
	var files []incomingAttachmentModel
	if err := tx.Where("document_id IN ?", ids).Order("created_at, id").Find(&files).Error; err != nil {
		return nil, fmt.Errorf("incomingDocumentRepo attachments: %w", err)
	}
	names := map[string]string{}
	if len(supplierIDs) > 0 {
		var ss []struct{ ID, Name string }
		if err := tx.Table("suppliers").Select("id, name").Where("id IN ?", supplierIDs).Scan(&ss).Error; err != nil {
			return nil, fmt.Errorf("incomingDocumentRepo suppliers: %w", err)
		}
		for _, s := range ss {
			names[s.ID] = s.Name
		}
	}
	type receiving struct {
		ID, PurchaseOrderID, InvoiceFileURL, InvoiceFileName, ContentType, ContentHash string
		CreatedAt                                                                      time.Time
	}
	recs := map[string]receiving{}
	if len(receivingIDs) > 0 {
		var rr []receiving
		if err := tx.Table("receiving_records").
			Select("id, purchase_order_id, invoice_file_url, invoice_file_name, content_type, content_hash, created_at").
			Where("id IN ?", receivingIDs).Scan(&rr).Error; err != nil {
			return nil, fmt.Errorf("incomingDocumentRepo receiving: %w", err)
		}
		for _, x := range rr {
			recs[x.ID] = x
		}
	}
	mails := map[string]incoming.Email{}
	if len(emailIDs) > 0 {
		var ee []incomingEmailModel
		if err := tx.Where("id IN ?", emailIDs).Find(&ee).Error; err != nil {
			return nil, fmt.Errorf("incomingDocumentRepo emails: %w", err)
		}
		for _, e := range ee {
			mails[e.ID] = emailFromModel(e)
		}
	}
	out := make([]incoming.Document, len(rows))
	at := make(map[string]int, len(rows))
	for i, m := range rows {
		d := modelToIncoming(m)
		if m.EmailID != nil {
			if e, ok := mails[*m.EmailID]; ok {
				d.Email = &e
			}
		}
		if m.SupplierID != nil {
			d.SupplierName = names[*m.SupplierID]
		}
		if m.ReceivingRecordID != nil {
			if rec, ok := recs[*m.ReceivingRecordID]; ok {
				po := rec.PurchaseOrderID
				d.PurchaseOrderID = &po
				d.Attachments = append(d.Attachments, incoming.Attachment{
					ID: rec.ID, DocumentID: m.ID, FileName: rec.InvoiceFileName, ContentType: rec.ContentType,
					SHA256: rec.ContentHash, URL: rec.InvoiceFileURL, FromReceiving: true, CreatedAt: rec.CreatedAt,
				})
			}
		}
		out[i] = d
		at[m.ID] = i
	}
	for _, l := range lines {
		d := &out[at[l.DocumentID]]
		d.Lines = append(d.Lines, incoming.Line{
			ID: l.ID, Position: l.Position, Description: l.Description, QuantityMilli: l.QuantityMilli,
			UnitPriceMinor: l.UnitPriceMinor, UnitPriceFractionE4: l.UnitPriceFractionE4, VATCodeID: l.VATCodeID, VATRateBasisPoints: l.VATRateBasisPoints,
			LedgerAccountID: l.LedgerAccountID, SelfAssessed: l.SelfAssessed,
		})
	}
	for _, p := range pays {
		d := &out[at[p.DocumentID]]
		d.Payments = append(d.Payments, incoming.Payment{ID: p.ID, DocumentID: p.DocumentID, PaidOn: p.PaidOn.UTC(), AmountMinor: p.AmountMinor, Note: p.Note, BankTransactionID: p.BankTransactionID, BankLink: p.BankLink, BatchItemID: p.PaymentBatchItemID, LedgerAccountID: p.LedgerAccountID, CreatedAt: p.CreatedAt})
	}
	for _, f := range files {
		d := &out[at[f.DocumentID]]
		d.Attachments = append(d.Attachments, incoming.Attachment{
			ID: f.ID, DocumentID: f.DocumentID, FileName: f.FileName, ContentType: f.ContentType,
			SizeBytes: f.SizeBytes, SHA256: f.SHA256, URL: f.URL, CreatedAt: f.CreatedAt,
		})
	}
	return out, nil
}

func incomingToModel(d *incoming.Document) incomingDocumentModel {
	return incomingDocumentModel{
		ID: d.ID, TenantID: d.TenantID, Kind: string(d.Kind), Status: string(d.Status), SupplierID: d.SupplierID,
		Reference: d.Reference, CorrectsReference: d.CorrectsReference, DocumentDate: d.DocumentDate, DueDate: d.DueDate, Currency: d.Currency, FXRateMicros: d.FXRateMicros,
		PricesIncludeTax: d.PricesIncludeTax, Notes: d.Notes, ReceivingRecordID: d.ReceivingRecordID, BookingID: d.DeliveryID,
		EmailID: emailIDOf(d), CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
	}
}

func emailIDOf(d *incoming.Document) *string {
	if d.Email == nil || d.Email.ID == "" {
		return nil
	}
	id := d.Email.ID
	return &id
}

func emailFromModel(m incomingEmailModel) incoming.Email {
	var at *time.Time
	if m.ReceivedAt != nil {
		r := m.ReceivedAt.UTC()
		at = &r
	}
	return incoming.Email{ID: m.ID, TenantID: m.TenantID, Key: m.MessageKey, From: m.Sender, Subject: m.Subject, ReceivedAt: at, CreatedAt: m.CreatedAt}
}

// CreateEmail stores a mail documents came with; a mail of the same key
// is incoming.ErrEmailAlreadyAdded.
func (r *IncomingDocumentRepo) CreateEmail(ctx context.Context, e *incoming.Email) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := incomingEmailModel{TenantID: e.TenantID, MessageKey: e.Key, Sender: e.From, Subject: e.Subject, ReceivedAt: e.ReceivedAt, CreatedAt: e.CreatedAt}
	res := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "message_key"}}, DoNothing: true}).Create(&m)
	if res.Error != nil {
		return fmt.Errorf("incomingDocumentRepo.CreateEmail: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return incoming.ErrEmailAlreadyAdded
	}
	e.ID = m.ID
	return nil
}

func modelToIncoming(m incomingDocumentModel) incoming.Document {
	return incoming.Document{
		ID: m.ID, TenantID: m.TenantID, Kind: incoming.Kind(m.Kind), Status: incoming.Status(m.Status), SupplierID: m.SupplierID,
		Reference: m.Reference, CorrectsReference: m.CorrectsReference, DocumentDate: utcDate(m.DocumentDate), DueDate: utcDate(m.DueDate), Currency: m.Currency, FXRateMicros: m.FXRateMicros,
		PricesIncludeTax: m.PricesIncludeTax, Notes: m.Notes, ReceivingRecordID: m.ReceivingRecordID, DeliveryID: m.BookingID,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// incomingConstraintError reads a refusal of the database: a line's
// category that is not a cost account (migration 285's trigger), or a
// delivery of another purchase order (migration 299's).
func incomingConstraintError(op string, err error) error {
	if strings.Contains(err.Error(), "LINE_CATEGORY_NOT_COST") {
		return incoming.ErrCategoryNotCost
	}
	if strings.Contains(err.Error(), "INCOMING_UNKNOWN_DELIVERY") {
		return incoming.ErrUnknownDelivery
	}
	return fmt.Errorf("incomingDocumentRepo.%s: %w", op, err)
}
