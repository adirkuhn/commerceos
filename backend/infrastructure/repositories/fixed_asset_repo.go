package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// FixedAssetRepo stores a shop's fixed assets and the months their
// depreciation posts under. RLS scopes it to the tenant in ctx; every
// call runs in the caller's tenant transaction.
type FixedAssetRepo struct{ db *gorm.DB }

func NewFixedAssetRepo(db *gorm.DB) *FixedAssetRepo { return &FixedAssetRepo{db: db} }

type fixedAssetModel struct {
	ID                    string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID              string `gorm:"type:uuid"`
	Name                  string
	Description           string
	AssetAccountID        string    `gorm:"type:uuid"`
	DepreciationAccountID string    `gorm:"type:uuid"`
	ExpenseAccountID      string    `gorm:"type:uuid"`
	PurchaseDate          time.Time `gorm:"type:date"`
	CostMinor             int64
	ResidualMinor         int64
	LifeMonths            int
	StartMonth            time.Time `gorm:"type:date"`
	ProrateFirstMonth     bool
	IncomingDocumentID    *string `gorm:"type:uuid"`
	IncomingLinePosition  *int
	DisposedOn            *time.Time `gorm:"type:date"`
	ProceedsMinor         int64
	ProceedsAccountID     *string `gorm:"type:uuid"`
	DeletedAt             *time.Time
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

func (fixedAssetModel) TableName() string { return "fixed_assets" }

func (r *FixedAssetRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("fixedAssetRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func assetToModel(a *assets.Asset) fixedAssetModel {
	m := fixedAssetModel{ID: a.ID, TenantID: a.TenantID, Name: a.Name, Description: a.Description,
		AssetAccountID: a.AssetAccountID, DepreciationAccountID: a.DepreciationAccountID, ExpenseAccountID: a.ExpenseAccountID,
		PurchaseDate: a.PurchaseDate, CostMinor: a.Cost, ResidualMinor: a.Residual, LifeMonths: a.LifeMonths, StartMonth: a.StartMonth,
		ProrateFirstMonth: a.ProrateFirstMonth, DisposedOn: a.DisposedOn, ProceedsMinor: a.Proceeds, ProceedsAccountID: a.ProceedsAccountID,
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
	if a.From != nil {
		doc, pos := a.From.DocumentID, a.From.Position
		m.IncomingDocumentID, m.IncomingLinePosition = &doc, &pos
	}
	return m
}

func modelToAsset(m fixedAssetModel) assets.Asset {
	a := assets.Asset{ID: m.ID, TenantID: m.TenantID, Name: m.Name, Description: m.Description,
		AssetAccountID: m.AssetAccountID, DepreciationAccountID: m.DepreciationAccountID, ExpenseAccountID: m.ExpenseAccountID,
		PurchaseDate: *utcDate(&m.PurchaseDate), Cost: m.CostMinor, Residual: m.ResidualMinor, LifeMonths: m.LifeMonths,
		StartMonth: *utcDate(&m.StartMonth), ProrateFirstMonth: m.ProrateFirstMonth, DisposedOn: utcDate(m.DisposedOn), Proceeds: m.ProceedsMinor,
		ProceedsAccountID: m.ProceedsAccountID, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
	if m.IncomingDocumentID != nil && m.IncomingLinePosition != nil {
		a.From = &assets.FromLine{DocumentID: *m.IncomingDocumentID, Position: *m.IncomingLinePosition}
	}
	return a
}

// assetConstraintError reads a refusal of the database.
func assetConstraintError(op string, err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "fixed_assets_line_idx"):
		return assets.ErrLineAlreadyAsset
	case strings.Contains(msg, "fixed_assets_tenant_id_") && strings.Contains(msg, "foreign key"):
		return assets.ErrAccountUnknown
	}
	return fmt.Errorf("fixedAssetRepo.%s: %w", op, err)
}

func (r *FixedAssetRepo) Create(ctx context.Context, a *assets.Asset) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := assetToModel(a)
	if err := tx.Omit("DeletedAt").Create(&m).Error; err != nil {
		return assetConstraintError("Create", err)
	}
	a.ID = m.ID
	return nil
}

func (r *FixedAssetRepo) Update(ctx context.Context, a *assets.Asset) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := assetToModel(a)
	res := tx.Model(&fixedAssetModel{}).Where("id = ? AND deleted_at IS NULL", a.ID).Select("*").Omit("ID", "TenantID", "CreatedAt", "DeletedAt").Updates(&m)
	if res.Error != nil {
		return assetConstraintError("Update", res.Error)
	}
	if res.RowsAffected == 0 {
		return assets.ErrNotFound
	}
	return nil
}

func (r *FixedAssetRepo) Delete(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&fixedAssetModel{}).Where("id = ? AND deleted_at IS NULL", id).Update("deleted_at", time.Now().UTC())
	if res.Error != nil {
		return fmt.Errorf("fixedAssetRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return assets.ErrNotFound
	}
	return nil
}

func (r *FixedAssetRepo) Get(ctx context.Context, id string) (*assets.Asset, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []fixedAssetModel
	if err := tx.Where("id = ? AND deleted_at IS NULL", id).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("fixedAssetRepo.Get: %w", err)
	}
	if len(rows) == 0 {
		return nil, assets.ErrNotFound
	}
	a := modelToAsset(rows[0])
	return &a, nil
}

func (r *FixedAssetRepo) List(ctx context.Context, f assets.Filter) ([]assets.Asset, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := tx.Where("deleted_at IS NULL")
	if f.Disposed != nil {
		if *f.Disposed {
			q = q.Where("disposed_on IS NOT NULL")
		} else {
			q = q.Where("disposed_on IS NULL")
		}
	}
	var rows []fixedAssetModel
	if err := q.Order("purchase_date DESC, created_at DESC, id DESC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("fixedAssetRepo.List: %w", err)
	}
	out := make([]assets.Asset, len(rows))
	for i, m := range rows {
		out[i] = modelToAsset(m)
	}
	return out, nil
}

func (r *FixedAssetRepo) ByLine(ctx context.Context, line assets.FromLine) (*assets.Asset, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []fixedAssetModel
	if err := tx.Where("incoming_document_id = ? AND incoming_line_position = ? AND deleted_at IS NULL", line.DocumentID, line.Position).
		Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("fixedAssetRepo.ByLine: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	a := modelToAsset(rows[0])
	return &a, nil
}

type fixedAssetMonthModel struct {
	ID       string    `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID string    `gorm:"type:uuid"`
	AssetID  string    `gorm:"type:uuid"`
	Month    time.Time `gorm:"type:date"`
}

func (fixedAssetMonthModel) TableName() string { return "fixed_asset_months" }

// DueMonthIDs records the months of every asset written off by asOf and
// returns their ids, oldest first.
func (r *FixedAssetRepo) DueMonthIDs(ctx context.Context, tenantID string, asOf time.Time) ([]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	list, err := r.List(ctx, assets.Filter{})
	if err != nil {
		return nil, err
	}
	var rows []fixedAssetMonthModel
	for _, a := range list {
		for _, m := range a.Due(asOf) {
			rows = append(rows, fixedAssetMonthModel{TenantID: tenantID, AssetID: a.ID, Month: m.Month})
		}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&rows, 500).Error; err != nil {
		return nil, fmt.Errorf("fixedAssetRepo.DueMonthIDs: %w", err)
	}
	due := map[string]bool{}
	for _, row := range rows {
		due[row.AssetID+row.Month.Format("2006-01-02")] = true
	}
	var all []fixedAssetMonthModel
	if err := tx.Raw(`SELECT m.id, m.asset_id, m.month FROM fixed_asset_months m JOIN fixed_assets a ON a.id = m.asset_id
		LEFT JOIN bookkeeping_settings s ON s.tenant_id = m.tenant_id
		WHERE a.deleted_at IS NULL AND (m.month < s.books_from) IS NOT TRUE ORDER BY m.month, a.purchase_date, a.id`).Scan(&all).Error; err != nil {
		return nil, fmt.Errorf("fixedAssetRepo.DueMonthIDs: %w", err)
	}
	var ids []string
	for _, m := range all {
		if due[m.AssetID+utcDate(&m.Month).Format("2006-01-02")] {
			ids = append(ids, m.ID)
		}
	}
	return ids, nil
}

// Month is the asset and month a depreciation month's id stands for;
// ok is false when there is no such month.
func (r *FixedAssetRepo) Month(ctx context.Context, id string) (assetID string, month time.Time, ok bool, err error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", time.Time{}, false, err
	}
	var rows []fixedAssetMonthModel
	if err := tx.Where("id = ?", id).Limit(1).Find(&rows).Error; err != nil {
		return "", time.Time{}, false, fmt.Errorf("fixedAssetRepo.Month: %w", err)
	}
	if len(rows) == 0 {
		return "", time.Time{}, false, nil
	}
	return rows[0].AssetID, *utcDate(&rows[0].Month), true, nil
}

// LineAccount is the expense account a purchase line was posted on --
// "" when it had no category (it went to suspense) -- and whether that
// line's document is booked, so its cost was posted at all.
func (r *FixedAssetRepo) LineAccount(ctx context.Context, line assets.FromLine) (account string, booked bool, err error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", false, err
	}
	var row struct {
		Account *string
		Booked  bool
		Found   bool
	}
	if err := tx.Raw(`SELECT l.ledger_account_id::text AS account,
			d.status = 'booked' AND d.kind IN ('purchase_invoice', 'receipt') AS booked, TRUE AS found
		FROM incoming_document_lines l JOIN incoming_documents d ON d.id = l.document_id
		WHERE l.document_id = ? AND l.position = ?`, line.DocumentID, line.Position).Scan(&row).Error; err != nil {
		return "", false, fmt.Errorf("fixedAssetRepo.LineAccount: %w", err)
	}
	if !row.Found {
		return "", false, nil
	}
	if row.Account != nil {
		account = *row.Account
	}
	return account, row.Booked, nil
}

// PostedMonths are an asset's months whose depreciation entry stands.
func (r *FixedAssetRepo) PostedMonths(ctx context.Context, assetID string) (map[time.Time]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Month   time.Time
		EntryID string
	}
	if err := tx.Raw(`SELECT m.month, e.id AS entry_id FROM fixed_asset_months m
		JOIN journal_entries e ON e.source_type = 'asset_depreciation' AND e.source_id = m.id
		WHERE m.asset_id = ? AND NOT EXISTS (SELECT 1 FROM journal_entries x WHERE x.reverses_entry_id = e.id)
		  AND e.reverses_entry_id IS NULL`, assetID).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("fixedAssetRepo.PostedMonths: %w", err)
	}
	out := map[time.Time]string{}
	for _, row := range rows {
		out[*utcDate(&row.Month)] = row.EntryID
	}
	return out, nil
}
