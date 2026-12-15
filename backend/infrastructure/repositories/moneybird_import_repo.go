package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// MoneybirdImportRepo stores the shops' imports from Moneybird
// (domain/mbimport.Store). RLS scopes it to the tenant in ctx; every call
// runs in the caller's tenant transaction.
type MoneybirdImportRepo struct{ db *gorm.DB }

func NewMoneybirdImportRepo(db *gorm.DB) *MoneybirdImportRepo { return &MoneybirdImportRepo{db: db} }

type moneybirdImportModel struct {
	ID                 string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID           string `gorm:"type:uuid"`
	AdministrationID   string
	AdministrationName string
	State              string
	Step               int
	Failures           int
	NextRunAt          time.Time
	LastError          string
	TokenEncrypted     *string
	CreatedAt          time.Time
	UpdatedAt          time.Time
	FinishedAt         *time.Time
}

func (moneybirdImportModel) TableName() string { return "moneybird_imports" }

type moneybirdImportStepModel struct {
	TenantID string `gorm:"type:uuid"`
	ImportID string `gorm:"primaryKey;type:uuid"`
	Kind     string `gorm:"primaryKey"`
	Total    int
	Done     int
	Failed   int
	Position int
}

func (moneybirdImportStepModel) TableName() string { return "moneybird_import_steps" }

type moneybirdImportLinkModel struct {
	TenantID         string `gorm:"primaryKey;type:uuid"`
	AdministrationID string `gorm:"primaryKey"`
	Kind             string `gorm:"primaryKey"`
	SourceID         string `gorm:"primaryKey"`
	TargetID         string
	Merged           bool
}

// ImportLinksTable keeps the bookkeeping import's links: what each of its
// records became here.
const ImportLinksTable = "moneybird_import_links"

func (moneybirdImportLinkModel) TableName() string { return ImportLinksTable }

type moneybirdImportProblemModel struct {
	TenantID string `gorm:"type:uuid"`
	ImportID string `gorm:"primaryKey;type:uuid"`
	Step     string `gorm:"primaryKey"`
	SourceID string `gorm:"primaryKey"`
	Message  string
	At       time.Time
	Note     bool
}

func (moneybirdImportProblemModel) TableName() string { return "moneybird_import_problems" }

type moneybirdImportReviewModel struct {
	TenantID         string `gorm:"primaryKey;type:uuid"`
	AdministrationID string `gorm:"primaryKey"`
	Kind             string `gorm:"primaryKey"`
	SourceID         string `gorm:"primaryKey"`
	CandidateID      string `gorm:"type:uuid"`
	Contact          []byte `gorm:"type:jsonb"`
	Decision         *string
	CreatedAt        time.Time
	DecidedAt        *time.Time
}

func (moneybirdImportReviewModel) TableName() string { return "moneybird_import_reviews" }

func reviewFromModel(m moneybirdImportReviewModel) (mbimport.Review, error) {
	r := mbimport.Review{Kind: m.Kind, SourceID: mbimport.ID(m.SourceID), CandidateID: m.CandidateID, CreatedAt: m.CreatedAt, DecidedAt: m.DecidedAt}
	if m.Decision != nil {
		r.Decision = mbimport.Decision(*m.Decision)
	}
	if len(m.Contact) > 0 {
		if err := json.Unmarshal(m.Contact, &r.Party); err != nil {
			return r, err
		}
	}
	return r, nil
}

func (r *MoneybirdImportRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("moneybirdImportRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func importToModel(j *mbimport.Job) moneybirdImportModel {
	m := moneybirdImportModel{ID: j.ID, TenantID: j.TenantID, AdministrationID: j.AdministrationID, AdministrationName: j.AdministrationName,
		State: string(j.State), Step: j.Step, Failures: j.Failures, NextRunAt: j.NextRunAt, LastError: j.LastError,
		CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt, FinishedAt: j.FinishedAt}
	if len(j.SealedToken) > 0 {
		s := string(j.SealedToken)
		m.TokenEncrypted = &s
	}
	return m
}

func importFromModel(m moneybirdImportModel, steps []moneybirdImportStepModel) *mbimport.Job {
	j := &mbimport.Job{ID: m.ID, TenantID: m.TenantID, AdministrationID: m.AdministrationID, AdministrationName: m.AdministrationName,
		State: mbimport.State(m.State), Step: m.Step, Failures: m.Failures, NextRunAt: m.NextRunAt, LastError: m.LastError,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt, FinishedAt: m.FinishedAt}
	if m.TokenEncrypted != nil {
		j.SealedToken = []byte(*m.TokenEncrypted)
	}
	for _, s := range steps {
		j.Progress = append(j.Progress, mbimport.StepProgress{Kind: s.Kind, Total: s.Total, Done: s.Done, Failed: s.Failed})
	}
	return j
}

func (r *MoneybirdImportRepo) steps(tx *gorm.DB, ids []string) (map[string][]moneybirdImportStepModel, error) {
	var rows []moneybirdImportStepModel
	if err := tx.Where("import_id IN ?", ids).Order("position").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := map[string][]moneybirdImportStepModel{}
	for _, s := range rows {
		out[s.ImportID] = append(out[s.ImportID], s)
	}
	return out, nil
}

func (r *MoneybirdImportRepo) Latest(ctx context.Context) (*mbimport.Job, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var found []moneybirdImportModel
	if err := tx.Order("state IN ('queued', 'running') DESC, created_at DESC, updated_at DESC").Limit(1).Find(&found).Error; err != nil {
		return nil, fmt.Errorf("moneybirdImportRepo.Latest: %w", err)
	}
	if len(found) == 0 {
		return nil, mbimport.ErrNotFound
	}
	m := found[0]
	steps, err := r.steps(tx, []string{m.ID})
	if err != nil {
		return nil, fmt.Errorf("moneybirdImportRepo.Latest: %w", err)
	}
	return importFromModel(m, steps[m.ID]), nil
}

func (r *MoneybirdImportRepo) saveSteps(tx *gorm.DB, j *mbimport.Job) error {
	rows := make([]moneybirdImportStepModel, len(j.Progress))
	for i, p := range j.Progress {
		rows[i] = moneybirdImportStepModel{TenantID: j.TenantID, ImportID: j.ID, Kind: p.Kind, Total: p.Total, Done: p.Done, Failed: p.Failed, Position: i}
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "import_id"}, {Name: "kind"}},
		DoUpdates: clause.AssignmentColumns([]string{"total", "done", "failed", "position"}),
	}).Create(&rows).Error
}

func (r *MoneybirdImportRepo) Create(ctx context.Context, j *mbimport.Job) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := importToModel(j)
	if err := tx.Create(&m).Error; err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return mbimport.ErrRunning
		}
		return fmt.Errorf("moneybirdImportRepo.Create: %w", err)
	}
	j.ID = m.ID
	if err := r.saveSteps(tx, j); err != nil {
		return fmt.Errorf("moneybirdImportRepo.Create: %w", err)
	}
	return nil
}

func (r *MoneybirdImportRepo) Save(ctx context.Context, j *mbimport.Job) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := importToModel(j)
	if err := tx.Model(&moneybirdImportModel{}).Where("id = ?", j.ID).Updates(map[string]any{
		"state": m.State, "step": m.Step, "failures": m.Failures, "next_run_at": m.NextRunAt, "last_error": m.LastError,
		"token_encrypted": m.TokenEncrypted, "updated_at": m.UpdatedAt, "finished_at": m.FinishedAt,
	}).Error; err != nil {
		return fmt.Errorf("moneybirdImportRepo.Save: %w", err)
	}
	if err := r.saveSteps(tx, j); err != nil {
		return fmt.Errorf("moneybirdImportRepo.Save: %w", err)
	}
	return nil
}

func (r *MoneybirdImportRepo) Due(ctx context.Context, now time.Time) ([]mbimport.Job, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []moneybirdImportModel
	// A run saves at least every few minutes; one still "running" long
	// after its last save died with its scheduler and is taken up again.
	stale := now.Add(-mbimport.StaleAfter)
	if err := tx.Where("(state = ? AND next_run_at <= ?) OR (state = ? AND updated_at < ?)",
		string(mbimport.Queued), now, string(mbimport.Running), stale).Order("next_run_at").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("moneybirdImportRepo.Due: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]string, len(rows))
	for i, m := range rows {
		ids[i] = m.ID
	}
	steps, err := r.steps(tx, ids)
	if err != nil {
		return nil, fmt.Errorf("moneybirdImportRepo.Due: %w", err)
	}
	out := make([]mbimport.Job, len(rows))
	for i, m := range rows {
		out[i] = *importFromModel(m, steps[m.ID])
	}
	return out, nil
}

func (r *MoneybirdImportRepo) Claim(ctx context.Context, id string, now time.Time) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	res := tx.Model(&moneybirdImportModel{}).
		Where("id = ? AND ((state = ? AND next_run_at <= ?) OR (state = ? AND updated_at < ?))",
			id, string(mbimport.Queued), now, string(mbimport.Running), now.Add(-mbimport.StaleAfter)).
		Updates(map[string]any{"state": string(mbimport.Running), "updated_at": now})
	if res.Error != nil {
		return false, fmt.Errorf("moneybirdImportRepo.Claim: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}

func (r *MoneybirdImportRepo) Target(ctx context.Context, administrationID, kind string, source mbimport.ID) (string, bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", false, err
	}
	var rows []moneybirdImportLinkModel
	if err := tx.Where("administration_id = ? AND kind = ? AND source_id = ?", administrationID, kind, string(source)).Limit(1).Find(&rows).Error; err != nil {
		return "", false, fmt.Errorf("moneybirdImportRepo.Target: %w", err)
	}
	if len(rows) == 0 {
		return "", false, nil
	}
	return rows[0].TargetID, true, nil
}

func (r *MoneybirdImportRepo) Links(ctx context.Context, administrationID, kind string) ([]mbimport.Link, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []moneybirdImportLinkModel
	if err := tx.Where("administration_id = ? AND kind = ?", administrationID, kind).Order("source_id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("moneybirdImportRepo.Links: %w", err)
	}
	out := make([]mbimport.Link, len(rows))
	for i, m := range rows {
		out[i] = mbimport.Link{Kind: m.Kind, SourceID: mbimport.ID(m.SourceID), TargetID: m.TargetID, Merged: m.Merged}
	}
	return out, nil
}

func (r *MoneybirdImportRepo) SaveLink(ctx context.Context, administrationID string, l mbimport.Link) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := moneybirdImportLinkModel{TenantID: tenant.IDFromContext(ctx), AdministrationID: administrationID, Kind: l.Kind, SourceID: string(l.SourceID), TargetID: l.TargetID, Merged: l.Merged}
	if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&m).Error; err != nil {
		return fmt.Errorf("moneybirdImportRepo.SaveLink: %w", err)
	}
	return nil
}

func (r *MoneybirdImportRepo) AddProblem(ctx context.Context, jobID string, p mbimport.Problem) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := moneybirdImportProblemModel{TenantID: tenant.IDFromContext(ctx), ImportID: jobID, Step: p.Step, SourceID: string(p.SourceID), Message: p.Message, At: p.At, Note: p.Note}
	if err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "import_id"}, {Name: "step"}, {Name: "source_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"message", "at", "note"}),
	}).Create(&m).Error; err != nil {
		return fmt.Errorf("moneybirdImportRepo.AddProblem: %w", err)
	}
	return nil
}

func (r *MoneybirdImportRepo) Problems(ctx context.Context, jobID string, limit int) ([]mbimport.Problem, int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if err := tx.Model(&moneybirdImportProblemModel{}).Where("import_id = ? AND NOT note", jobID).Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("moneybirdImportRepo.Problems: %w", err)
	}
	var rows []moneybirdImportProblemModel
	if err := tx.Where("import_id = ?", jobID).Order("note DESC, at, step, source_id").Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("moneybirdImportRepo.Problems: %w", err)
	}
	out := make([]mbimport.Problem, len(rows))
	for i, m := range rows {
		out[i] = mbimport.Problem{Step: m.Step, SourceID: mbimport.ID(m.SourceID), Message: m.Message, At: m.At, Note: m.Note}
	}
	return out, int(total), nil
}

func (r *MoneybirdImportRepo) AddReview(ctx context.Context, administrationID string, rv mbimport.Review) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	contact, err := json.Marshal(rv.Party)
	if err != nil {
		return err
	}
	m := moneybirdImportReviewModel{TenantID: tenant.IDFromContext(ctx), AdministrationID: administrationID, Kind: rv.Kind,
		SourceID: string(rv.SourceID), CandidateID: rv.CandidateID, Contact: contact, CreatedAt: rv.CreatedAt}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&m).Error; err != nil {
		return fmt.Errorf("moneybirdImportRepo.AddReview: %w", err)
	}
	return nil
}

func (r *MoneybirdImportRepo) Review(ctx context.Context, administrationID, kind string, source mbimport.ID) (*mbimport.Review, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []moneybirdImportReviewModel
	if err := tx.Where("administration_id = ? AND kind = ? AND source_id = ?", administrationID, kind, string(source)).Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("moneybirdImportRepo.Review: %w", err)
	}
	if len(rows) == 0 {
		return nil, mbimport.ErrNotFound
	}
	rv, err := reviewFromModel(rows[0])
	if err != nil {
		return nil, fmt.Errorf("moneybirdImportRepo.Review: %w", err)
	}
	return &rv, nil
}

// SaveReview writes the decision. A decided contact's details are dropped:
// it is a customer or supplier here now.
func (r *MoneybirdImportRepo) SaveReview(ctx context.Context, administrationID string, rv mbimport.Review) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	updates := map[string]any{"decision": nil, "decided_at": nil}
	if !rv.Pending() {
		updates = map[string]any{"decision": string(rv.Decision), "decided_at": rv.DecidedAt, "contact": gorm.Expr("'{}'::jsonb")}
	}
	if err := tx.Model(&moneybirdImportReviewModel{}).
		Where("administration_id = ? AND kind = ? AND source_id = ?", administrationID, rv.Kind, string(rv.SourceID)).
		Updates(updates).Error; err != nil {
		return fmt.Errorf("moneybirdImportRepo.SaveReview: %w", err)
	}
	return nil
}

func (r *MoneybirdImportRepo) PendingReviews(ctx context.Context, administrationID string, limit int) ([]mbimport.Review, int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, 0, err
	}
	q := tx.Model(&moneybirdImportReviewModel{}).Where("administration_id = ? AND decision IS NULL", administrationID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("moneybirdImportRepo.PendingReviews: %w", err)
	}
	var rows []moneybirdImportReviewModel
	if err := tx.Where("administration_id = ? AND decision IS NULL", administrationID).Order("created_at, kind, source_id").
		Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("moneybirdImportRepo.PendingReviews: %w", err)
	}
	out := make([]mbimport.Review, 0, len(rows))
	for _, m := range rows {
		rv, err := reviewFromModel(m)
		if err != nil {
			return nil, 0, fmt.Errorf("moneybirdImportRepo.PendingReviews: %w", err)
		}
		out = append(out, rv)
	}
	return out, int(total), nil
}

func (r *MoneybirdImportRepo) Summary(ctx context.Context, administrationID string) (mbimport.Summary, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return mbimport.Summary{}, err
	}
	var out mbimport.Summary
	err = tx.Raw(`SELECT
		(SELECT count(*) FROM moneybird_import_links WHERE administration_id = ? AND kind IN ('customer', 'supplier') AND merged) AS merged,
		(SELECT count(*) FROM moneybird_import_links WHERE administration_id = ? AND kind IN ('customer', 'supplier') AND NOT merged) AS created,
		(SELECT count(*) FROM moneybird_import_reviews WHERE administration_id = ? AND decision IS NULL) AS to_review`,
		administrationID, administrationID, administrationID).Row().Scan(&out.Merged, &out.Created, &out.ToReview)
	if err != nil {
		return out, fmt.Errorf("moneybirdImportRepo.Summary: %w", err)
	}
	return out, nil
}

type moneybirdImportSettingsModel struct {
	TenantID       string `gorm:"primaryKey;type:uuid"`
	TokenEncrypted string
	SetAt          time.Time
}

func (moneybirdImportSettingsModel) TableName() string { return "moneybird_import_settings" }

func (r *MoneybirdImportRepo) StoredToken(ctx context.Context) (*mbimport.SavedToken, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []moneybirdImportSettingsModel
	if err := tx.Limit(1).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("moneybirdImportRepo.StoredToken: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &mbimport.SavedToken{Sealed: []byte(rows[0].TokenEncrypted), SetAt: rows[0].SetAt}, nil
}

func (r *MoneybirdImportRepo) SaveToken(ctx context.Context, t mbimport.SavedToken) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := moneybirdImportSettingsModel{TenantID: tenant.IDFromContext(ctx), TokenEncrypted: string(t.Sealed), SetAt: t.SetAt}
	if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&m).Error; err != nil {
		return fmt.Errorf("moneybirdImportRepo.SaveToken: %w", err)
	}
	return nil
}

func (r *MoneybirdImportRepo) DeleteToken(ctx context.Context) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Where("tenant_id = ?", tenant.IDFromContext(ctx)).Delete(&moneybirdImportSettingsModel{}).Error; err != nil {
		return fmt.Errorf("moneybirdImportRepo.DeleteToken: %w", err)
	}
	return nil
}
