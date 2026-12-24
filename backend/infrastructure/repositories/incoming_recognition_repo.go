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
	// LineChoice is NULL when there is nothing to choose.
	LineChoice []byte `gorm:"type:jsonb"`
	ReadAt     *time.Time
	UpdatedAt  time.Time
	AIReads    int `gorm:"column:ai_reads"`
	// AIReadReservations: the reads of AIReads still reserved
	// (incoming.Recognition.ReserveAIRead). The older ai_reads_reserved
	// and ai_read_reserved_at columns are no longer used.
	AIReadReservations []byte `gorm:"column:ai_read_reservations;type:jsonb"`
}

// recognitionOrigins is the origins column.
type recognitionOrigins struct {
	Fields map[incoming.Field]incoming.Origin `json:"fields,omitempty"`
	Lines  []incoming.LineOrigin              `json:"lines,omitempty"`
}

// recognitionLineChoice is the line_choice column. A line's self-assessed
// VAT is not kept: it is read from its VAT code.
type recognitionLineChoice struct {
	Lines            []choiceLine                       `json:"lines"`
	LineOrigins      []incoming.LineOrigin              `json:"line_origins,omitempty"`
	PricesIncludeTax bool                               `json:"prices_include_tax"`
	Marks            map[incoming.Field]incoming.Mark   `json:"marks,omitempty"`
	Origins          map[incoming.Field]incoming.Origin `json:"origins,omitempty"`
}

type choiceLine struct {
	Description    string `json:"description"`
	QuantityMilli  int64  `json:"quantity_milli"`
	UnitPriceMinor int64  `json:"unit_price_minor"`
	// UnitPriceFractionE4 is the price below the cent (incoming.Line);
	// absent in a choice saved before #293.
	UnitPriceFractionE4 int64   `json:"unit_price_fraction_e4,omitempty"`
	VATCodeID           *string `json:"vat_code_id,omitempty"`
	VATRateBasisPoints  int     `json:"vat_rate_basis_points"`
	LedgerAccountID     *string `json:"ledger_account_id,omitempty"`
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
	return getRecognition(tx, documentID, false)
}

// LockRecognition returns the document's recognition locked FOR UPDATE
// until the transaction ends, first storing a pending one when it has none
// (two first readers insert one row: the second waits for the first's and
// keeps it).
func (r *IncomingDocumentRepo) LockRecognition(ctx context.Context, d incoming.Document, now time.Time) (*incoming.Recognition, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	m, err := recognitionRow(incoming.NewRecognition(d, now))
	if err != nil {
		return nil, err
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&m).Error; err != nil {
		return nil, fmt.Errorf("start recognition: %w", err)
	}
	rec, err := getRecognition(tx, d.ID, true)
	if err == nil && rec == nil {
		err = fmt.Errorf("lock recognition: document %s has none", d.ID)
	}
	return rec, err
}

// getRecognition reads a document's recognition, locked FOR UPDATE when
// lock is set; nil, nil when it has none.
func getRecognition(tx *gorm.DB, documentID string, lock bool) (*incoming.Recognition, error) {
	q := tx.Where("document_id = ?", documentID)
	if lock {
		q = q.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate})
	}
	var m incomingRecognitionModel
	var err error
	if err := q.Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("get recognition: %w", err)
	}
	rec := &incoming.Recognition{
		DocumentID: m.DocumentID, TenantID: m.TenantID, Status: incoming.ReadStatus(m.Status), Source: m.Source, ErrorCode: m.ErrorCode,
		ReadTotalMinor: m.ReadTotalMinor, MemoryDocumentID: m.MemoryDocumentID, ReadAt: m.ReadAt, UpdatedAt: m.UpdatedAt, AIReads: m.AIReads, Marks: map[incoming.Field]incoming.Mark{},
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
	if len(m.AIReadReservations) > 0 {
		if err := json.Unmarshal(m.AIReadReservations, &rec.AIReadReservations); err != nil {
			return nil, fmt.Errorf("recognition AI read reservations: %w", err)
		}
	}
	if len(m.Supplier) > 0 {
		if err := json.Unmarshal(m.Supplier, &rec.Supplier); err != nil {
			return nil, fmt.Errorf("recognition supplier: %w", err)
		}
	}
	if len(m.LineChoice) > 0 {
		if rec.LineChoice, err = lineChoiceOf(tx, m.LineChoice); err != nil {
			return nil, err
		}
	}
	return rec, nil
}

// lineChoiceOf reads the line_choice column, and whether each line's VAT
// code is self-assessed.
func lineChoiceOf(tx *gorm.DB, raw []byte) (*incoming.LineChoice, error) {
	var c recognitionLineChoice
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("recognition line choice: %w", err)
	}
	var codes []string
	for _, l := range c.Lines {
		if l.VATCodeID != nil {
			codes = append(codes, *l.VATCodeID)
		}
	}
	self := map[string]bool{}
	if len(codes) > 0 {
		var rows []struct {
			ID           string
			SelfAssessed bool
		}
		if err := tx.Table("vat_codes AS vc").Select("vc.id, "+selfAssessedSQL()).Where("vc.id IN ?", codes).Scan(&rows).Error; err != nil {
			return nil, fmt.Errorf("recognition line choice vat codes: %w", err)
		}
		for _, r := range rows {
			self[r.ID] = r.SelfAssessed
		}
	}
	out := &incoming.LineChoice{LineOrigins: c.LineOrigins, PricesIncludeTax: c.PricesIncludeTax, Marks: c.Marks, Origins: c.Origins}
	for _, l := range c.Lines {
		line := incoming.Line{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, UnitPriceFractionE4: l.UnitPriceFractionE4,
			VATCodeID: l.VATCodeID, VATRateBasisPoints: l.VATRateBasisPoints, LedgerAccountID: l.LedgerAccountID}
		if l.VATCodeID != nil {
			line.SelfAssessed = self[*l.VATCodeID]
		}
		out.Lines = append(out.Lines, line)
	}
	return out, nil
}

// lineChoiceJSON is the line_choice column of a choice; nil for none.
func lineChoiceJSON(c *incoming.LineChoice) ([]byte, error) {
	if c == nil {
		return nil, nil
	}
	out := recognitionLineChoice{Lines: []choiceLine{}, LineOrigins: c.LineOrigins, PricesIncludeTax: c.PricesIncludeTax, Marks: c.Marks, Origins: c.Origins}
	for _, l := range c.Lines {
		out.Lines = append(out.Lines, choiceLine{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, UnitPriceFractionE4: l.UnitPriceFractionE4,
			VATCodeID: l.VATCodeID, VATRateBasisPoints: l.VATRateBasisPoints, LedgerAccountID: l.LedgerAccountID})
	}
	return json.Marshal(out)
}

// SaveRecognition inserts or replaces a document's recognition.
func (r *IncomingDocumentRepo) SaveRecognition(ctx context.Context, rec *incoming.Recognition) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m, err := recognitionRow(rec)
	if err != nil {
		return err
	}
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "document_id"}}, UpdateAll: true}).Create(&m).Error; err != nil {
		return fmt.Errorf("save recognition: %w", err)
	}
	return nil
}

// recognitionRow is rec as stored.
func recognitionRow(rec *incoming.Recognition) (incomingRecognitionModel, error) {
	marks := rec.Marks
	if marks == nil {
		marks = map[incoming.Field]incoming.Mark{}
	}
	mj, err := json.Marshal(marks)
	if err != nil {
		return incomingRecognitionModel{}, err
	}
	oj, err := json.Marshal(recognitionOrigins{Fields: rec.Origins, Lines: rec.LineOrigins})
	if err != nil {
		return incomingRecognitionModel{}, err
	}
	sj, err := json.Marshal(rec.Supplier)
	if err != nil {
		return incomingRecognitionModel{}, err
	}
	cj, err := lineChoiceJSON(rec.LineChoice)
	if err != nil {
		return incomingRecognitionModel{}, err
	}
	reservations := rec.AIReadReservations
	if reservations == nil {
		reservations = []incoming.AIReadReservation{}
	}
	rj, err := json.Marshal(reservations)
	if err != nil {
		return incomingRecognitionModel{}, err
	}
	touched := textArray{}
	for _, f := range rec.Touched {
		touched = append(touched, string(f))
	}
	return incomingRecognitionModel{
		DocumentID: rec.DocumentID, TenantID: rec.TenantID, Status: string(rec.Status), Source: rec.Source, ErrorCode: rec.ErrorCode,
		Marks: mj, Origins: oj, Touched: touched, Supplier: sj, ReadTotalMinor: rec.ReadTotalMinor, MemoryDocumentID: rec.MemoryDocumentID,
		LineChoice: cj, ReadAt: rec.ReadAt, UpdatedAt: rec.UpdatedAt, AIReads: rec.AIReads,
		AIReadReservations: rj,
	}, nil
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
