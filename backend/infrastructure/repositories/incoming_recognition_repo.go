package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type incomingRecognitionModel struct {
	DocumentID       string `gorm:"primaryKey;type:uuid"`
	TenantID         string `gorm:"type:uuid"`
	Status           string
	Source           string
	ErrorCode        string
	Marks            []byte    `gorm:"type:jsonb"`
	Origins          []byte    `gorm:"type:jsonb"`
	Touched          textArray `gorm:"column:touched;type:text[]"`
	Supplier         []byte    `gorm:"type:jsonb"`
	ReadTotalMinor   *int64
	MemoryDocumentID *string `gorm:"type:uuid"`
	ReadAt           *time.Time
	UpdatedAt        time.Time
}

// recognitionOrigins is the origins column.
type recognitionOrigins struct {
	Fields map[incoming.Field]incoming.Origin `json:"fields,omitempty"`
	Lines  []incoming.LineOrigin              `json:"lines,omitempty"`
}

func (incomingRecognitionModel) TableName() string { return "incoming_recognitions" }

type supplierMemoryModel struct {
	TenantID        string  `gorm:"primaryKey;type:uuid"`
	SupplierID      string  `gorm:"primaryKey;type:uuid"`
	Kind            string  `gorm:"primaryKey"`
	DescriptionKey  string  `gorm:"primaryKey"`
	LedgerAccountID *string `gorm:"type:uuid"`
	VATCodeID       *string `gorm:"column:vat_code_id;type:uuid"`
	DocumentID      *string `gorm:"type:uuid"`
	UpdatedAt       time.Time
}

func (supplierMemoryModel) TableName() string { return "supplier_memories" }

// GetRecognition returns nil, nil for a document never read.
func (r *IncomingDocumentRepo) GetRecognition(ctx context.Context, documentID string) (*incoming.Recognition, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m incomingRecognitionModel
	if err := tx.Where("document_id = ?", documentID).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get recognition: %w", err)
	}
	rec := &incoming.Recognition{
		DocumentID: m.DocumentID, TenantID: m.TenantID, Status: incoming.ReadStatus(m.Status), Source: m.Source, ErrorCode: m.ErrorCode,
		ReadTotalMinor: m.ReadTotalMinor, MemoryDocumentID: m.MemoryDocumentID, ReadAt: m.ReadAt, UpdatedAt: m.UpdatedAt, Marks: map[incoming.Field]incoming.Mark{},
	}
	for _, f := range m.Touched {
		rec.Touched = append(rec.Touched, incoming.Field(f))
	}
	if len(m.Marks) > 0 {
		if err := json.Unmarshal(m.Marks, &rec.Marks); err != nil {
			return nil, fmt.Errorf("recognition marks: %w", err)
		}
	}
	if len(m.Origins) > 0 {
		var o recognitionOrigins
		if err := json.Unmarshal(m.Origins, &o); err != nil {
			return nil, fmt.Errorf("recognition origins: %w", err)
		}
		rec.Origins, rec.LineOrigins = o.Fields, o.Lines
	}
	if len(m.Supplier) > 0 {
		if err := json.Unmarshal(m.Supplier, &rec.Supplier); err != nil {
			return nil, fmt.Errorf("recognition supplier: %w", err)
		}
	}
	return rec, nil
}

// SaveRecognition inserts or replaces a document's recognition.
func (r *IncomingDocumentRepo) SaveRecognition(ctx context.Context, rec *incoming.Recognition) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	marks := rec.Marks
	if marks == nil {
		marks = map[incoming.Field]incoming.Mark{}
	}
	mj, err := json.Marshal(marks)
	if err != nil {
		return err
	}
	oj, err := json.Marshal(recognitionOrigins{Fields: rec.Origins, Lines: rec.LineOrigins})
	if err != nil {
		return err
	}
	sj, err := json.Marshal(rec.Supplier)
	if err != nil {
		return err
	}
	touched := textArray{}
	for _, f := range rec.Touched {
		touched = append(touched, string(f))
	}
	m := incomingRecognitionModel{
		DocumentID: rec.DocumentID, TenantID: rec.TenantID, Status: string(rec.Status), Source: rec.Source, ErrorCode: rec.ErrorCode,
		Marks: mj, Origins: oj, Touched: touched, Supplier: sj, ReadTotalMinor: rec.ReadTotalMinor, MemoryDocumentID: rec.MemoryDocumentID,
		ReadAt: rec.ReadAt, UpdatedAt: rec.UpdatedAt,
	}
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "document_id"}}, UpdateAll: true}).Create(&m).Error; err != nil {
		return fmt.Errorf("save recognition: %w", err)
	}
	return nil
}

// Remember stores what booked documents taught, replacing older lessons
// for the same supplier, kind and description.
func (r *IncomingDocumentRepo) Remember(ctx context.Context, entries []incoming.MemoryEntry) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	tenantID, now := tenant.IDFromContext(ctx), time.Now().UTC()
	rows := make([]supplierMemoryModel, 0, len(entries))
	for _, e := range entries {
		var doc *string
		if e.DocumentID != "" {
			id := e.DocumentID
			doc = &id
		}
		rows = append(rows, supplierMemoryModel{TenantID: tenantID, SupplierID: e.SupplierID, Kind: string(e.Kind), DescriptionKey: e.DescriptionKey,
			LedgerAccountID: e.LedgerAccountID, VATCodeID: e.VATCodeID, DocumentID: doc, UpdatedAt: now})
	}
	err = tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "supplier_id"}, {Name: "kind"}, {Name: "description_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"ledger_account_id", "vat_code_id", "document_id", "updated_at"}),
	}).Create(&rows).Error
	if err != nil {
		return fmt.Errorf("remember supplier: %w", err)
	}
	return nil
}

// Memory is what a supplier's booked documents of a kind were booked with;
// a credit note's are a purchase invoice's (incoming.Kind.MemoryKind).
func (r *IncomingDocumentRepo) Memory(ctx context.Context, supplierID string, kind incoming.Kind) (incoming.SupplierMemory, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return incoming.SupplierMemory{}, err
	}
	var rows []supplierMemoryModel
	if err := tx.Where("supplier_id = ? AND kind = ?", supplierID, string(kind.MemoryKind())).Find(&rows).Error; err != nil {
		return incoming.SupplierMemory{}, fmt.Errorf("supplier memory: %w", err)
	}
	out := incoming.SupplierMemory{Lines: map[string]incoming.Remembered{}}
	for _, m := range rows {
		rem := incoming.Remembered{LedgerAccountID: m.LedgerAccountID, VATCodeID: m.VATCodeID}
		if m.DocumentID != nil {
			rem.DocumentID = *m.DocumentID
		}
		if m.DescriptionKey == "" {
			out.Usual = &rem
			continue
		}
		out.Lines[m.DescriptionKey] = rem
	}
	return out, nil
}
