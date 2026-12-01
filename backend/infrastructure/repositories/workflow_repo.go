package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// WorkflowRepo stores workflows.Workflow in invoice_workflows, its texts in
// invoice_workflow_texts.
type WorkflowRepo struct{ db *gorm.DB }

func NewWorkflowRepo(db *gorm.DB) *WorkflowRepo { return &WorkflowRepo{db: db} }

var _ workflows.Repository = (*WorkflowRepo)(nil)

// paymentTextKind is the kind of a workflow's payment texts.
const paymentTextKind = "payment"

type workflowModel struct {
	ID              string    `gorm:"column:id;primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID        string    `gorm:"column:tenant_id"`
	Name            string    `gorm:"column:name"`
	PaymentTermDays int       `gorm:"column:payment_term_days"`
	NumberFormat    string    `gorm:"column:number_format"`
	IsDefault       bool      `gorm:"column:is_default"`
	CreatedAt       time.Time `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt       time.Time `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (workflowModel) TableName() string { return "invoice_workflows" }

type workflowTextModel struct {
	TenantID   string `gorm:"column:tenant_id"`
	WorkflowID string `gorm:"column:workflow_id;primaryKey"`
	Language   string `gorm:"column:language;primaryKey"`
	Kind       string `gorm:"column:kind;primaryKey"`
	Body       string `gorm:"column:body"`
}

func (workflowTextModel) TableName() string { return "invoice_workflow_texts" }

func (r *WorkflowRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("workflowRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *WorkflowRepo) List(ctx context.Context) ([]workflows.Workflow, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []workflowModel
	if err := tx.Order("lower(name), id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("workflowRepo.List: %w", err)
	}
	var texts []workflowTextModel
	if err := tx.Where("kind = ?", paymentTextKind).Find(&texts).Error; err != nil {
		return nil, fmt.Errorf("workflowRepo.List texts: %w", err)
	}
	out := make([]workflows.Workflow, len(rows))
	for i, m := range rows {
		out[i] = toWorkflow(m, texts)
	}
	return out, nil
}

func (r *WorkflowRepo) Get(ctx context.Context, id string) (*workflows.Workflow, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m workflowModel
	if err := tx.Where("id = ?", id).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, workflows.ErrNotFound
		}
		return nil, fmt.Errorf("workflowRepo.Get: %w", err)
	}
	var texts []workflowTextModel
	if err := tx.Where("workflow_id = ? AND kind = ?", id, paymentTextKind).Find(&texts).Error; err != nil {
		return nil, fmt.Errorf("workflowRepo.Get texts: %w", err)
	}
	w := toWorkflow(m, texts)
	return &w, nil
}

func (r *WorkflowRepo) Create(ctx context.Context, w *workflows.Workflow) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := workflowModel{TenantID: w.TenantID, Name: w.Name, PaymentTermDays: w.PaymentTermDays, NumberFormat: string(w.NumberFormat), IsDefault: w.IsDefault,
		CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt}
	if err := tx.Create(&m).Error; err != nil {
		return workflowWriteErr("Create", err)
	}
	w.ID = m.ID
	return r.saveTexts(tx, w)
}

func (r *WorkflowRepo) Update(ctx context.Context, w *workflows.Workflow) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&workflowModel{}).Where("id = ?", w.ID).
		Updates(map[string]any{"name": w.Name, "payment_term_days": w.PaymentTermDays, "number_format": string(w.NumberFormat), "updated_at": w.UpdatedAt})
	if res.Error != nil {
		return workflowWriteErr("Update", res.Error)
	}
	if res.RowsAffected == 0 {
		return workflows.ErrNotFound
	}
	return r.saveTexts(tx, w)
}

// saveTexts makes the stored payment texts w's: languages left out lose
// theirs.
func (r *WorkflowRepo) saveTexts(tx *gorm.DB, w *workflows.Workflow) error {
	keep := []string{}
	for lang, body := range w.PaymentTexts {
		keep = append(keep, lang)
		m := workflowTextModel{TenantID: w.TenantID, WorkflowID: w.ID, Language: lang, Kind: paymentTextKind, Body: body}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "workflow_id"}, {Name: "language"}, {Name: "kind"}},
			DoUpdates: clause.AssignmentColumns([]string{"body"}),
		}).Create(&m).Error; err != nil {
			return fmt.Errorf("workflowRepo.saveTexts: %w", err)
		}
	}
	q := tx.Where("workflow_id = ? AND kind = ?", w.ID, paymentTextKind)
	if len(keep) > 0 {
		q = q.Where("language NOT IN ?", keep)
	}
	if err := q.Delete(&workflowTextModel{}).Error; err != nil {
		return fmt.Errorf("workflowRepo.saveTexts delete: %w", err)
	}
	return nil
}

func (r *WorkflowRepo) Delete(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&workflowModel{})
	if res.Error != nil {
		return fmt.Errorf("workflowRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return workflows.ErrNotFound
	}
	return nil
}

func (r *WorkflowRepo) SetDefault(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Model(&workflowModel{}).Where("is_default AND id <> ?", id).Update("is_default", false).Error; err != nil {
		return fmt.Errorf("workflowRepo.SetDefault: %w", err)
	}
	res := tx.Model(&workflowModel{}).Where("id = ?", id).Update("is_default", true)
	if res.Error != nil {
		return fmt.Errorf("workflowRepo.SetDefault: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return workflows.ErrNotFound
	}
	return nil
}

func toWorkflow(m workflowModel, texts []workflowTextModel) workflows.Workflow {
	w := workflows.Workflow{ID: m.ID, TenantID: m.TenantID, Name: m.Name, PaymentTermDays: m.PaymentTermDays, NumberFormat: workflows.NumberFormat(m.NumberFormat),
		IsDefault: m.IsDefault, PaymentTexts: map[string]string{}, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
	for _, t := range texts {
		if t.WorkflowID == m.ID {
			w.PaymentTexts[t.Language] = t.Body
		}
	}
	return w
}

func workflowWriteErr(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "invoice_workflows_tenant_name_idx" {
		return workflows.ErrNameTaken
	}
	return fmt.Errorf("workflowRepo.%s: %w", op, err)
}
