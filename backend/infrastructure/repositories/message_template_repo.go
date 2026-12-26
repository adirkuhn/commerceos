package repositories

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// messageTemplateChannels is a zero-dependency []messaging.Channel <-> jsonb
// Scanner/Valuer, same convention as pms_repo.go's stringSlice.
type messageTemplateChannels []messaging.Channel

func (c messageTemplateChannels) Value() (driver.Value, error) {
	if len(c) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal([]messaging.Channel(c))
	return string(b), err
}

func (c *messageTemplateChannels) Scan(value any) error {
	if value == nil {
		*c = nil
		return nil
	}
	var b []byte
	switch v := value.(type) {
	case []byte:
		b = v
	case string:
		b = []byte(v)
	default:
		return fmt.Errorf("messageTemplateChannels.Scan: unsupported type %T", value)
	}
	return json.Unmarshal(b, (*[]messaging.Channel)(c))
}

type messageTemplateModel struct {
	ID       string                  `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID string                  `gorm:"column:tenant_id;not null;type:uuid"`
	Name     string                  `gorm:"column:name;not null"`
	Category string                  `gorm:"column:category;not null"`
	Channels messageTemplateChannels `gorm:"column:channels;type:jsonb;not null"`
	Subject  string                  `gorm:"column:subject;not null"`
	Body     string                  `gorm:"column:body;not null"`
	TextBody string                  `gorm:"column:text_body;not null;default:''"`
	Design   nullableJSON            `gorm:"column:design;type:jsonb"`
	// TextLanguage: NULL for a template the previous release saved.
	TextLanguage *string                                   `gorm:"column:text_language"`
	Translations jsonbValue[map[string]storedTemplateText] `gorm:"column:translations;type:jsonb;not null;default:'{}'"`
	DefaultKey   string                                    `gorm:"column:default_key;not null;default:''"`
	Enabled      bool                                      `gorm:"column:enabled;not null"`
	CreatedAt    time.Time                                 `gorm:"column:created_at"`
	UpdatedAt    time.Time                                 `gorm:"column:updated_at"`
}

func (messageTemplateModel) TableName() string { return "message_templates" }

// storedTemplateText is one language's words in message_templates.translations.
type storedTemplateText struct {
	Subject  string          `json:"subject"`
	Body     string          `json:"body"`
	TextBody string          `json:"text_body"`
	Design   json.RawMessage `json:"design,omitempty"`
}

func storedTranslations(tr map[locale.Locale]mcDomain.TemplateText) jsonbValue[map[string]storedTemplateText] {
	out := make(map[string]storedTemplateText, len(tr))
	for l, t := range tr {
		out[string(l)] = storedTemplateText{Subject: t.Subject, Body: t.Body, TextBody: t.TextBody, Design: json.RawMessage(t.Design)}
	}
	return jsonbValue[map[string]storedTemplateText]{V: out}
}

func translationsOf(stored map[string]storedTemplateText) map[locale.Locale]mcDomain.TemplateText {
	out := make(map[locale.Locale]mcDomain.TemplateText, len(stored))
	for l, t := range stored {
		var design []byte
		if len(t.Design) > 0 && string(t.Design) != "null" {
			design = []byte(t.Design)
		}
		out[locale.Locale(l)] = mcDomain.TemplateText{Subject: t.Subject, Body: t.Body, TextBody: t.TextBody, Design: design}
	}
	return out
}

type MessageTemplateRepo struct{ db *gorm.DB }

func NewMessageTemplateRepo(db *gorm.DB) *MessageTemplateRepo { return &MessageTemplateRepo{db: db} }

func (r *MessageTemplateRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("messageTemplateRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *MessageTemplateRepo) Create(ctx context.Context, t *mcDomain.MessageTemplate) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := toMessageTemplateModel(*t)
	if err := tx.Create(&m).Error; err != nil {
		return fmt.Errorf("messageTemplateRepo.Create: %w", err)
	}
	t.ID = m.ID
	return nil
}

func (r *MessageTemplateRepo) FindByID(ctx context.Context, id string) (*mcDomain.MessageTemplate, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m messageTemplateModel
	err = tx.Where("id = ?", id).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, mcDomain.ErrTemplateNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("messageTemplateRepo.FindByID: %w", err)
	}
	out := toMessageTemplateDomain(m)
	return &out, nil
}

func (r *MessageTemplateRepo) ListByTenant(ctx context.Context) ([]mcDomain.MessageTemplate, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []messageTemplateModel
	if err := tx.Order("created_at desc").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("messageTemplateRepo.ListByTenant: %w", err)
	}
	out := make([]mcDomain.MessageTemplate, len(rows))
	for i, row := range rows {
		out[i] = toMessageTemplateDomain(row)
	}
	return out, nil
}

func (r *MessageTemplateRepo) Update(ctx context.Context, t *mcDomain.MessageTemplate) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := toMessageTemplateModel(*t)
	if err := tx.Model(&messageTemplateModel{}).Where("id = ?", t.ID).Updates(map[string]any{
		"name": m.Name, "category": m.Category, "channels": m.Channels,
		"subject": m.Subject, "body": m.Body, "text_body": m.TextBody, "design": m.Design,
		"text_language": m.TextLanguage, "translations": m.Translations,
		"enabled": m.Enabled, "updated_at": m.UpdatedAt,
	}).Error; err != nil {
		return fmt.Errorf("messageTemplateRepo.Update: %w", err)
	}
	return nil
}

func (r *MessageTemplateRepo) Delete(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Where("id = ?", id).Delete(&messageTemplateModel{}).Error; err != nil {
		return fmt.Errorf("messageTemplateRepo.Delete: %w", err)
	}
	return nil
}

func toMessageTemplateModel(t mcDomain.MessageTemplate) messageTemplateModel {
	return messageTemplateModel{
		ID: t.ID, TenantID: t.TenantID, Name: t.Name, Category: string(t.Category),
		Channels: messageTemplateChannels(t.Channels), Subject: t.Subject, Body: t.Body,
		TextBody: t.TextBody, Design: nullableJSON(t.Design), DefaultKey: t.DefaultKey,
		TextLanguage: textLanguageColumn(t.TextLanguage), Translations: storedTranslations(t.Translations),
		Enabled: t.Enabled, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}

func textLanguageColumn(l locale.Locale) *string {
	if l == "" {
		return nil
	}
	s := string(l)
	return &s
}

func toMessageTemplateDomain(m messageTemplateModel) mcDomain.MessageTemplate {
	return mcDomain.MessageTemplate{
		ID: m.ID, TenantID: m.TenantID, Name: m.Name, Category: mcDomain.Category(m.Category),
		Channels: []messaging.Channel(m.Channels), Subject: m.Subject, Body: m.Body,
		TextBody: m.TextBody, Design: []byte(m.Design), DefaultKey: m.DefaultKey,
		TextLanguage: textLanguageOf(m.TextLanguage), Translations: translationsOf(m.Translations.V),
		Enabled: m.Enabled, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

func textLanguageOf(l *string) locale.Locale {
	if l == nil {
		return ""
	}
	return locale.Locale(*l)
}

// nullableJSON stores raw JSON in a nullable jsonb column: empty is NULL.
type nullableJSON []byte

func (j nullableJSON) Value() (driver.Value, error) {
	if len(j) == 0 {
		return nil, nil
	}
	return string(j), nil
}

func (j *nullableJSON) Scan(value any) error {
	switch v := value.(type) {
	case nil:
		*j = nil
	case []byte:
		*j = append((*j)[:0], v...)
	case string:
		*j = []byte(v)
	default:
		return fmt.Errorf("nullableJSON.Scan: unsupported type %T", value)
	}
	return nil
}
