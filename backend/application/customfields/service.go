// Package customfields holds the use cases for a shop's own extra fields:
// keeping their definitions and the values its records have for them.
package customfields

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	cf "github.com/adirkuhn/commerceos/domain/customfields"
	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Service keeps a shop's custom fields. Owners and admins change the
// definitions; anyone who may edit a record fills in its values. Events
// name ids, never values.
type Service struct {
	db     *gorm.DB
	repo   cf.Repository
	outbox eventrecord.Enqueuer
	now    func() time.Time
}

func NewService(db *gorm.DB, repo cf.Repository, outbox eventrecord.Enqueuer) *Service {
	return &Service{db: db, repo: repo, outbox: outbox, now: func() time.Time { return time.Now().UTC() }}
}

// Definitions is the shop's fields in their order, archived ones too;
// entity nil lists every kind of record.
func (s *Service) Definitions(ctx context.Context, entity *cf.Entity) ([]cf.Definition, error) {
	if entity != nil && !entity.Valid() {
		return nil, cf.ErrUnknownEntity
	}
	var out []cf.Definition
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.repo.ListDefinitions(ctx, entity)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listCustomFields: %w", err)
	}
	return out, nil
}

// Create adds a field after the others of its kind of record.
func (s *Service) Create(ctx context.Context, in cf.Input) (*cf.Definition, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, cf.ErrAdminOnly
	}
	var d *cf.Definition
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		existing, err := s.repo.ListDefinitions(ctx, &in.Entity)
		if err != nil && !errors.Is(err, cf.ErrUnknownEntity) {
			return err
		}
		position := 0
		for _, e := range existing {
			if e.Position >= position {
				position = e.Position + 1
			}
		}
		if d, err = cf.New(tenant.IDFromContext(ctx), in, position, s.now()); err != nil {
			return err
		}
		if err := s.repo.CreateDefinition(ctx, d); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.CustomFieldCreated, d.ID, shape(*d))
	})
	if err != nil {
		return nil, fmt.Errorf("createCustomField: %w", err)
	}
	return d, nil
}

// Update changes a field's labels, type, options and flags; a field with
// values keeps its type and the options records picked.
func (s *Service) Update(ctx context.Context, id string, in cf.Input) (*cf.Definition, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, cf.ErrAdminOnly
	}
	var d *cf.Definition
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		if d, err = s.repo.GetDefinition(ctx, id); err != nil {
			return err
		}
		has, err := s.repo.HasValues(ctx, id)
		if err != nil {
			return err
		}
		var used []string
		if d.Type == cf.Select {
			if used, err = s.repo.UsedOptions(ctx, id); err != nil {
				return err
			}
		}
		if err := d.Revise(in, has, used, s.now()); err != nil {
			return err
		}
		if err := s.repo.UpdateDefinition(ctx, d); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.CustomFieldUpdated, d.ID, shape(*d))
	})
	if err != nil {
		return nil, fmt.Errorf("updateCustomField: %w", err)
	}
	return d, nil
}

// Archive puts a field away: forms and PDFs leave it out, values stay.
func (s *Service) Archive(ctx context.Context, id string) (*cf.Definition, error) {
	return s.setArchived(ctx, id, true)
}

// Restore brings an archived field back, with the values it had.
func (s *Service) Restore(ctx context.Context, id string) (*cf.Definition, error) {
	return s.setArchived(ctx, id, false)
}

func (s *Service) setArchived(ctx context.Context, id string, archive bool) (*cf.Definition, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, cf.ErrAdminOnly
	}
	var d *cf.Definition
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		if d, err = s.repo.GetDefinition(ctx, id); err != nil {
			return err
		}
		if d.Archived() == archive {
			return nil
		}
		now := s.now()
		d.ArchivedAt, d.UpdatedAt = nil, now
		action := events.CustomFieldRestored
		if archive {
			d.ArchivedAt, action = &now, events.CustomFieldArchived
		}
		if err := s.repo.UpdateDefinition(ctx, d); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, action, d.ID, eventrecord.Data{"entity": string(d.Entity)})
	})
	if err != nil {
		return nil, fmt.Errorf("archiveCustomField: %w", err)
	}
	return d, nil
}

// Reorder puts the fields of one kind of record in the order ids lists.
func (s *Service) Reorder(ctx context.Context, entity cf.Entity, ids []string) ([]cf.Definition, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, cf.ErrAdminOnly
	}
	if !entity.Valid() {
		return nil, cf.ErrUnknownEntity
	}
	var out []cf.Definition
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		defs, err := s.repo.ListDefinitions(ctx, &entity)
		if err != nil {
			return err
		}
		if out, err = cf.Reorder(defs, ids, s.now()); err != nil {
			return err
		}
		if err := s.repo.SavePositions(ctx, out); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.CustomFieldsReordered, tenant.IDFromContext(ctx),
			eventrecord.Data{"entity": string(entity), "count": len(out)})
	})
	if err != nil {
		return nil, fmt.Errorf("reorderCustomFields: %w", err)
	}
	return out, nil
}

// Values is what one record has filled in, for any of its fields.
func (s *Service) Values(ctx context.Context, entity cf.Entity, entityID string) ([]cf.Value, error) {
	if !entity.Valid() {
		return nil, cf.ErrUnknownEntity
	}
	var out []cf.Value
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		state, err := s.repo.EntityState(ctx, entity, entityID)
		if err != nil {
			return err
		}
		if state == cf.StateMissing {
			return cf.ErrRecordMissing
		}
		out, err = s.repo.Values(ctx, entity, entityID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getCustomFieldValues: %w", err)
	}
	return out, nil
}

// ValuesFor is the values of many records of one kind, by record id, for
// lists.
func (s *Service) ValuesFor(ctx context.Context, entity cf.Entity, entityIDs []string) (map[string][]cf.Value, error) {
	if !entity.Valid() {
		return nil, cf.ErrUnknownEntity
	}
	var out map[string][]cf.Value
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.repo.ValuesFor(ctx, entity, entityIDs)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listCustomFieldValues: %w", err)
	}
	return out, nil
}

// SetValues changes the fields raw names (definition id → value as
// text; "" clears it) and leaves the others. Only fields in use of the
// record's kind are set; an issued invoice, final quote or booked
// incoming document keeps its values.
func (s *Service) SetValues(ctx context.Context, entity cf.Entity, entityID string, raw map[string]string) ([]cf.Value, error) {
	if !entity.Valid() {
		return nil, cf.ErrUnknownEntity
	}
	var out []cf.Value
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		state, err := s.repo.EntityState(ctx, entity, entityID)
		if err != nil {
			return err
		}
		switch state {
		case cf.StateMissing:
			return cf.ErrRecordMissing
		case cf.StateFixed:
			return cf.ErrFixed
		}
		defs, err := s.repo.ListDefinitions(ctx, &entity)
		if err != nil {
			return err
		}
		byID := map[string]cf.Definition{}
		for _, d := range defs {
			byID[d.ID] = d
		}
		var changed []string
		var values []cf.Value
		for id, text := range raw {
			d, ok := byID[id]
			if !ok {
				if _, err := s.repo.GetDefinition(ctx, id); err == nil {
					return cf.ErrWrongEntity
				}
				return cf.ErrNotFound
			}
			if d.Archived() {
				return cf.ErrArchived
			}
			v, set, err := cf.Parse(d, text)
			if err != nil {
				return fmt.Errorf("%s: %w", d.Key, err)
			}
			changed = append(changed, id)
			if set {
				values = append(values, v)
			}
		}
		sort.Strings(changed)
		if err := s.repo.SetValues(ctx, entityID, changed, values); err != nil {
			return err
		}
		if out, err = s.repo.Values(ctx, entity, entityID); err != nil {
			return err
		}
		if len(changed) == 0 {
			return nil
		}
		return eventrecord.Record(ctx, s.outbox, events.CustomFieldValuesChanged, entityID,
			eventrecord.Data{"entity": string(entity), "definition_ids": changed})
	})
	if err != nil {
		return nil, fmt.Errorf("setCustomFieldValues: %w", err)
	}
	return out, nil
}

func shape(d cf.Definition) eventrecord.Data {
	return eventrecord.Data{"entity": string(d.Entity), "type": string(d.Type), "required": d.Required, "show_on_pdf": d.ShowOnPDF}
}

// Printed is the custom fields a document prints, in its own tenant
// transaction (application/documents reads documents outside one).
func (s *Service) Printed(ctx context.Context, entity cf.Entity, entityID, lang string) ([]documents.Field, error) {
	var out []documents.Field
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = NewPrinter(s.repo).Printed(ctx, entity, entityID, lang)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("printedCustomFields: %w", err)
	}
	return out, nil
}

// Required checks, in the caller's transaction, that a record has every
// required field in use filled in -- before an invoice is issued, a
// quote made final or an incoming document booked.
type Required struct{ repo cf.Repository }

func NewRequired(repo cf.Repository) *Required { return &Required{repo: repo} }

// Check fails with ErrRequiredMissing naming the empty fields (in lang).
func (r *Required) Check(ctx context.Context, entity cf.Entity, entityID, lang string) error {
	defs, err := r.repo.ListDefinitions(ctx, &entity)
	if err != nil {
		return err
	}
	needed := false
	for _, d := range defs {
		needed = needed || (d.Required && !d.Archived())
	}
	if !needed {
		return nil
	}
	values, err := r.repo.Values(ctx, entity, entityID)
	if err != nil {
		return err
	}
	if missing := cf.Missing(defs, values, lang); len(missing) > 0 {
		return fmt.Errorf("%w: %s", cf.ErrRequiredMissing, joinLabels(missing))
	}
	return nil
}

func joinLabels(l []string) string {
	out := ""
	for i, s := range l {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}

// Printer reads, in the caller's transaction, the fields a document
// prints: those in use marked to show on the PDF that it filled in, in
// the document's language.
type Printer struct{ repo cf.Repository }

func NewPrinter(repo cf.Repository) *Printer { return &Printer{repo: repo} }

// yesNo is "yes" and "no" in each document language.
var yesNo = map[string][2]string{"en": {"Yes", "No"}, "nl": {"Ja", "Nee"}, "pt-BR": {"Sim", "Não"}}

func (p *Printer) Printed(ctx context.Context, entity cf.Entity, entityID, lang string) ([]documents.Field, error) {
	defs, err := p.repo.ListDefinitions(ctx, &entity)
	if err != nil {
		return nil, err
	}
	var shown []cf.Definition
	for _, d := range defs {
		if d.ShowOnPDF && !d.Archived() {
			shown = append(shown, d)
		}
	}
	if len(shown) == 0 {
		return nil, nil
	}
	values, err := p.repo.Values(ctx, entity, entityID)
	if err != nil {
		return nil, err
	}
	byDef := map[string]cf.Value{}
	for _, v := range values {
		byDef[v.DefinitionID] = v
	}
	words, ok := yesNo[lang]
	if !ok {
		words = yesNo["en"]
	}
	var out []documents.Field
	for _, d := range shown {
		v, ok := byDef[d.ID]
		if !ok {
			continue
		}
		out = append(out, documents.Field{Label: d.Label(lang), Value: cf.Display(d, v, lang, words[0], words[1])})
	}
	return out, nil
}
