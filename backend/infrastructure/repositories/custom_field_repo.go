package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	cf "github.com/adirkuhn/commerceos/domain/customfields"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// CustomFieldRepo stores custom field definitions in
// custom_field_definitions and record values in custom_field_values, each
// value in the column of its field's type.
type CustomFieldRepo struct{ db *gorm.DB }

func NewCustomFieldRepo(db *gorm.DB) *CustomFieldRepo { return &CustomFieldRepo{db: db} }

var _ cf.Repository = (*CustomFieldRepo)(nil)

type customFieldDefinitionModel struct {
	ID         string     `gorm:"column:id;primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID   string     `gorm:"column:tenant_id"`
	Entity     string     `gorm:"column:entity"`
	Key        string     `gorm:"column:key"`
	Labels     []byte     `gorm:"column:labels;type:jsonb"`
	Type       string     `gorm:"column:type"`
	Options    []byte     `gorm:"column:options;type:jsonb"`
	Required   bool       `gorm:"column:required"`
	ShowOnPDF  bool       `gorm:"column:show_on_pdf"`
	Position   int        `gorm:"column:position"`
	ArchivedAt *time.Time `gorm:"column:archived_at"`
	CreatedAt  time.Time  `gorm:"column:created_at;autoCreateTime:false"`
	UpdatedAt  time.Time  `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (customFieldDefinitionModel) TableName() string { return "custom_field_definitions" }

type customFieldValueModel struct {
	TenantID     string     `gorm:"column:tenant_id;primaryKey"`
	DefinitionID string     `gorm:"column:definition_id;primaryKey"`
	EntityID     string     `gorm:"column:entity_id;primaryKey"`
	ValueText    *string    `gorm:"column:value_text"`
	ValueNumber  *string    `gorm:"column:value_number"`
	ValueDate    *time.Time `gorm:"column:value_date;type:date"`
	ValueBoolean *bool      `gorm:"column:value_boolean"`
	UpdatedAt    time.Time  `gorm:"column:updated_at;autoUpdateTime:false"`
}

func (customFieldValueModel) TableName() string { return "custom_field_values" }

// optionJSON is an option as kept in the options column.
type optionJSON struct {
	Key    string    `json:"key"`
	Labels cf.Labels `json:"labels"`
}

func (r *CustomFieldRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("customFieldRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *CustomFieldRepo) ListDefinitions(ctx context.Context, entity *cf.Entity) ([]cf.Definition, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := tx.Order("entity, position, created_at")
	if entity != nil {
		q = q.Where("entity = ?", string(*entity))
	}
	var rows []customFieldDefinitionModel
	if err := q.Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("customFieldRepo.ListDefinitions: %w", err)
	}
	out := make([]cf.Definition, 0, len(rows))
	for _, m := range rows {
		d, err := toCustomFieldDefinition(m)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func (r *CustomFieldRepo) GetDefinition(ctx context.Context, id string) (*cf.Definition, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m customFieldDefinitionModel
	if err := tx.Where("id = ?", id).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, cf.ErrNotFound
		}
		return nil, fmt.Errorf("customFieldRepo.GetDefinition: %w", err)
	}
	d, err := toCustomFieldDefinition(m)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *CustomFieldRepo) CreateDefinition(ctx context.Context, d *cf.Definition) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m, err := fromCustomFieldDefinition(*d)
	if err != nil {
		return err
	}
	if err := tx.Create(&m).Error; err != nil {
		return customFieldDefinitionError("customFieldRepo.CreateDefinition", err)
	}
	d.ID = m.ID
	return nil
}

func (r *CustomFieldRepo) UpdateDefinition(ctx context.Context, d *cf.Definition) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m, err := fromCustomFieldDefinition(*d)
	if err != nil {
		return err
	}
	res := tx.Model(&customFieldDefinitionModel{}).Where("id = ?", d.ID).Updates(map[string]any{
		"labels": m.Labels, "type": m.Type, "options": m.Options, "required": m.Required, "show_on_pdf": m.ShowOnPDF,
		"archived_at": m.ArchivedAt, "updated_at": m.UpdatedAt,
	})
	if res.Error != nil {
		return customFieldDefinitionError("customFieldRepo.UpdateDefinition", res.Error)
	}
	if res.RowsAffected == 0 {
		return cf.ErrNotFound
	}
	return nil
}

func (r *CustomFieldRepo) SavePositions(ctx context.Context, defs []cf.Definition) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	for _, d := range defs {
		if err := tx.Model(&customFieldDefinitionModel{}).Where("id = ?", d.ID).
			Updates(map[string]any{"position": d.Position, "updated_at": d.UpdatedAt}).Error; err != nil {
			return fmt.Errorf("customFieldRepo.SavePositions: %w", err)
		}
	}
	return nil
}

func (r *CustomFieldRepo) UsedOptions(ctx context.Context, definitionID string) ([]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var keys []string
	if err := tx.Model(&customFieldValueModel{}).Where("definition_id = ?", definitionID).
		Distinct().Pluck("value_text", &keys).Error; err != nil {
		return nil, fmt.Errorf("customFieldRepo.UsedOptions: %w", err)
	}
	return keys, nil
}

func (r *CustomFieldRepo) HasValues(ctx context.Context, definitionID string) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	var n int64
	if err := tx.Model(&customFieldValueModel{}).Where("definition_id = ?", definitionID).Limit(1).Count(&n).Error; err != nil {
		return false, fmt.Errorf("customFieldRepo.HasValues: %w", err)
	}
	return n > 0, nil
}

func (r *CustomFieldRepo) Values(ctx context.Context, entity cf.Entity, entityID string) ([]cf.Value, error) {
	all, err := r.ValuesFor(ctx, entity, []string{entityID})
	if err != nil {
		return nil, err
	}
	return all[entityID], nil
}

func (r *CustomFieldRepo) ValuesFor(ctx context.Context, entity cf.Entity, entityIDs []string) (map[string][]cf.Value, error) {
	out := map[string][]cf.Value{}
	if len(entityIDs) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []customFieldValueModel
	err = tx.Select("custom_field_values.definition_id, custom_field_values.entity_id, value_text, value_number::text AS value_number, value_date, value_boolean").
		Joins("JOIN custom_field_definitions d ON d.tenant_id = custom_field_values.tenant_id AND d.id = custom_field_values.definition_id").
		Where("d.entity = ? AND custom_field_values.entity_id IN ?", string(entity), entityIDs).
		Order("d.position, d.created_at").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("customFieldRepo.ValuesFor: %w", err)
	}
	for _, m := range rows {
		v := cf.Value{DefinitionID: m.DefinitionID, Text: m.ValueText, Bool: m.ValueBoolean}
		if m.ValueNumber != nil {
			n := trimNumber(*m.ValueNumber)
			v.Number = &n
		}
		if m.ValueDate != nil {
			d := time.Date(m.ValueDate.Year(), m.ValueDate.Month(), m.ValueDate.Day(), 0, 0, 0, 0, time.UTC)
			v.Date = &d
		}
		out[m.EntityID] = append(out[m.EntityID], v)
	}
	return out, nil
}

// trimNumber drops the trailing zeros NUMERIC(21,6) prints.
func trimNumber(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

func (r *CustomFieldRepo) SetValues(ctx context.Context, entityID string, changed []string, values []cf.Value) error {
	if len(changed) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	tenantID := tenant.IDFromContext(ctx)
	set := map[string]cf.Value{}
	for _, v := range values {
		set[v.DefinitionID] = v
	}
	now := time.Now().UTC()
	for _, defID := range changed {
		v, keep := set[defID]
		if !keep {
			if err := tx.Where("definition_id = ? AND entity_id = ?", defID, entityID).Delete(&customFieldValueModel{}).Error; err != nil {
				return customFieldValueError("customFieldRepo.SetValues", err)
			}
			continue
		}
		m := customFieldValueModel{TenantID: tenantID, DefinitionID: defID, EntityID: entityID, ValueText: v.Text, ValueNumber: v.Number,
			ValueDate: v.Date, ValueBoolean: v.Bool, UpdatedAt: now}
		err := tx.Exec(`INSERT INTO custom_field_values (tenant_id, definition_id, entity_id, value_text, value_number, value_date, value_boolean, updated_at)
			VALUES (?, ?, ?, ?, ?::numeric, ?, ?, ?)
			ON CONFLICT (tenant_id, definition_id, entity_id) DO UPDATE SET value_text = EXCLUDED.value_text, value_number = EXCLUDED.value_number,
				value_date = EXCLUDED.value_date, value_boolean = EXCLUDED.value_boolean, updated_at = EXCLUDED.updated_at`,
			m.TenantID, m.DefinitionID, m.EntityID, m.ValueText, m.ValueNumber, m.ValueDate, m.ValueBoolean, m.UpdatedAt).Error
		if err != nil {
			return customFieldValueError("customFieldRepo.SetValues", err)
		}
	}
	return nil
}

func (r *CustomFieldRepo) EntityState(ctx context.Context, entity cf.Entity, entityID string) (cf.EntityState, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", err
	}
	var state string
	if err := tx.Raw("SELECT custom_field_entity_state(?::uuid, ?, ?::uuid)", tenant.IDFromContext(ctx), string(entity), entityID).Scan(&state).Error; err != nil {
		return "", fmt.Errorf("customFieldRepo.EntityState: %w", err)
	}
	return cf.EntityState(state), nil
}

func (r *CustomFieldRepo) SearchText(ctx context.Context, entity cf.Entity, q string, limit int) ([]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	pattern := "%" + escapeLike(q) + "%"
	err = tx.Model(&customFieldValueModel{}).
		Joins("JOIN custom_field_definitions d ON d.tenant_id = custom_field_values.tenant_id AND d.id = custom_field_values.definition_id").
		Where("d.entity = ? AND d.archived_at IS NULL AND d.type IN ('text', 'long_text', 'url', 'email') AND custom_field_values.value_text ILIKE ?",
			string(entity), pattern).
		Distinct().Limit(limit).Pluck("custom_field_values.entity_id", &ids).Error
	if err != nil {
		return nil, fmt.Errorf("customFieldRepo.SearchText: %w", err)
	}
	return ids, nil
}


func customFieldDefinitionError(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case pgErr.Code == "23505" && pgErr.ConstraintName == "custom_field_definitions_tenant_id_entity_key_key":
			return fmt.Errorf("%s: %w", op, cf.ErrKeyTaken)
		case pgErr.Code == "23514" && pgErr.ConstraintName == "custom_field_definitions_type_fixed":
			return fmt.Errorf("%s: %w", op, cf.ErrTypeFixed)
		}
	}
	return fmt.Errorf("%s: %w", op, err)
}

func customFieldValueError(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.ConstraintName {
		case "custom_field_values_fixed":
			return fmt.Errorf("%s: %w", op, cf.ErrFixed)
		case "custom_field_values_entity_fkey":
			return fmt.Errorf("%s: %w", op, cf.ErrRecordMissing)
		case "custom_field_values_type":
			return fmt.Errorf("%s: %w", op, cf.ErrInvalidValue)
		}
	}
	return fmt.Errorf("%s: %w", op, err)
}

func fromCustomFieldDefinition(d cf.Definition) (customFieldDefinitionModel, error) {
	labels, err := json.Marshal(d.Labels)
	if err != nil {
		return customFieldDefinitionModel{}, err
	}
	m := customFieldDefinitionModel{ID: d.ID, TenantID: d.TenantID, Entity: string(d.Entity), Key: d.Key, Labels: labels, Type: string(d.Type),
		Required: d.Required, ShowOnPDF: d.ShowOnPDF, Position: d.Position, ArchivedAt: d.ArchivedAt, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt}
	if d.Type == cf.Select {
		opts := make([]optionJSON, len(d.Options))
		for i, o := range d.Options {
			opts[i] = optionJSON{Key: o.Key, Labels: o.Labels}
		}
		if m.Options, err = json.Marshal(opts); err != nil {
			return customFieldDefinitionModel{}, err
		}
	}
	return m, nil
}

func toCustomFieldDefinition(m customFieldDefinitionModel) (cf.Definition, error) {
	d := cf.Definition{ID: m.ID, TenantID: m.TenantID, Position: m.Position, ArchivedAt: m.ArchivedAt, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
	d.Entity, d.Key, d.Type, d.Required, d.ShowOnPDF = cf.Entity(m.Entity), m.Key, cf.Type(m.Type), m.Required, m.ShowOnPDF
	if err := json.Unmarshal(m.Labels, &d.Labels); err != nil {
		return cf.Definition{}, fmt.Errorf("customFieldRepo: labels of %s: %w", m.ID, err)
	}
	if len(m.Options) > 0 {
		var opts []optionJSON
		if err := json.Unmarshal(m.Options, &opts); err != nil {
			return cf.Definition{}, fmt.Errorf("customFieldRepo: options of %s: %w", m.ID, err)
		}
		for _, o := range opts {
			d.Options = append(d.Options, cf.Option{Key: o.Key, Labels: o.Labels})
		}
	}
	return d, nil
}
