// Package workflows holds the use cases for a shop's invoice workflows.
package workflows

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// numberPeeker reads which number a series gives next.
type numberPeeker interface {
	PeekNumber(ctx context.Context, format string, year int) (int, error)
}

// Service keeps a shop's invoice workflows. A shop that has none gets the
// standard workflow stored as its default the first time it lists or adds
// them.
type Service struct {
	db           *gorm.DB
	repo         workflows.Repository
	outbox       eventrecord.Enqueuer
	now          func() time.Time
	numbers      numberPeeker
	rules        workflows.RuleRepository
	ruleSettings workflows.RuleSettingsRepository
	methods      paymentMethods
	senders      senderChecker
}

func NewService(db *gorm.DB, repo workflows.Repository, outbox eventrecord.Enqueuer) *Service {
	return &Service{db: db, repo: repo, outbox: outbox, now: func() time.Time { return time.Now().UTC() }}
}

// WithNumbers reads the number series, for NextNumber. Without them every
// series reads as not started.
func (s *Service) WithNumbers(n numberPeeker) *Service {
	s.numbers = n
	return s
}

// WithClock sets what "now" is, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// NextNumber is the number an invoice numbered by format would get if it
// were issued today: the workflow editor's preview.
func (s *Service) NextNumber(ctx context.Context, format string) (string, error) {
	f := workflows.NumberFormat(strings.TrimSpace(format))
	if err := f.Check(); err != nil {
		return "", fmt.Errorf("nextNumber: %w", err)
	}
	year, n := s.now().Year(), 1
	if s.numbers != nil {
		err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
			var err error
			n, err = s.numbers.PeekNumber(ctx, string(f), f.SeriesYear(year))
			return err
		})
		if err != nil {
			return "", fmt.Errorf("nextNumber: %w", err)
		}
	}
	return f.Number(year, n), nil
}

// List is the shop's workflows by name, the standard one stored first if
// it has none.
func (s *Service) List(ctx context.Context) ([]workflows.Workflow, error) {
	var out []workflows.Workflow
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.ensure(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listWorkflows: %w", err)
	}
	return out, nil
}

// Stored is the shop's workflows as they are, none stored for a shop that
// never listed them (it follows workflows.Standard). For reading only.
func (s *Service) Stored(ctx context.Context) ([]workflows.Workflow, error) {
	var out []workflows.Workflow
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.repo.List(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("storedWorkflows: %w", err)
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, id string) (*workflows.Workflow, error) {
	var out *workflows.Workflow
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.repo.Get(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getWorkflow: %w", err)
	}
	return out, nil
}

func (s *Service) Create(ctx context.Context, in workflows.Input) (*workflows.Workflow, error) {
	w, err := workflows.New(tenant.IDFromContext(ctx), in, s.now())
	if err != nil {
		return nil, fmt.Errorf("createWorkflow: %w", err)
	}
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		all, err := s.ensure(ctx)
		if err != nil {
			return err
		}
		if taken(all, w.Name, "") {
			return workflows.ErrNameTaken
		}
		return s.create(ctx, w)
	})
	if err != nil {
		return nil, fmt.Errorf("createWorkflow: %w", err)
	}
	return w, nil
}

func (s *Service) Update(ctx context.Context, id string, in workflows.Input) (*workflows.Workflow, error) {
	var w *workflows.Workflow
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		all, err := s.repo.List(ctx)
		if err != nil {
			return err
		}
		if w, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		before := *w
		if err := w.Revise(in, s.now()); err != nil {
			return err
		}
		if taken(all, w.Name, w.ID) {
			return workflows.ErrNameTaken
		}
		if err := s.repo.Update(ctx, w); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.WorkflowUpdated, w.ID, eventrecord.NewChanges().
			Set("name", before.Name, w.Name).
			Set("payment_term_days", before.PaymentTermDays, w.PaymentTermDays).
			Set("number_format", string(before.NumberFormat), string(w.NumberFormat)).
			Set("payment_text_languages", languages(before.PaymentTexts), languages(w.PaymentTexts)).
			Set("reminders_on", before.Reminders.On, w.Reminders.On).
			Set("reminder_first_days", before.Reminders.FirstAfterDays, w.Reminders.FirstAfterDays).
			Set("reminder_repeat_days", before.Reminders.RepeatDays, w.Reminders.RepeatDays).
			Set("reminder_max", before.Reminders.Max, w.Reminders.Max).
			Set("reminder_subject_languages", languages(before.ReminderSubjects), languages(w.ReminderSubjects)).
			Set("reminder_text_languages", languages(before.ReminderBodies), languages(w.ReminderBodies)).
			Set("email_subject_languages", languages(before.EmailSubjects), languages(w.EmailSubjects)).
			Set("email_text_languages", languages(before.EmailBodies), languages(w.EmailBodies)))
	})
	if err != nil {
		return nil, fmt.Errorf("updateWorkflow: %w", err)
	}
	return w, nil
}

// SetPaymentText replaces the workflow's payment text in lang alone, as
// typed on an invoice's sheet: every invoice following it prints the new
// text from then on (issued ones keep theirs).
func (s *Service) SetPaymentText(ctx context.Context, id, lang, text string) (*workflows.Workflow, error) {
	var w *workflows.Workflow
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		if w, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		before := languages(w.PaymentTexts)
		if err := w.SetPaymentText(lang, text, s.now()); err != nil {
			return err
		}
		if err := s.repo.Update(ctx, w); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.WorkflowUpdated, w.ID, eventrecord.NewChanges().
			Set("payment_text_languages", before, languages(w.PaymentTexts)))
	})
	if err != nil {
		return nil, fmt.Errorf("setWorkflowPaymentText: %w", err)
	}
	return w, nil
}

// Delete drops a workflow other than the default; what followed it
// follows the default.
func (s *Service) Delete(ctx context.Context, id string) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		w, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if w.IsDefault {
			return workflows.ErrDefaultNotDeleted
		}
		if err := s.repo.Delete(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.WorkflowDeleted, id, eventrecord.Data{"name": w.Name})
	})
	if err != nil {
		return fmt.Errorf("deleteWorkflow: %w", err)
	}
	return nil
}

// SetDefault makes id the shop's default workflow.
func (s *Service) SetDefault(ctx context.Context, id string) (*workflows.Workflow, error) {
	var w *workflows.Workflow
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		all, err := s.repo.List(ctx)
		if err != nil {
			return err
		}
		if w, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		if w.IsDefault {
			return nil
		}
		previous := ""
		for _, o := range all {
			if o.IsDefault {
				previous = o.ID
			}
		}
		if err := s.repo.SetDefault(ctx, id); err != nil {
			return err
		}
		w.IsDefault = true
		return eventrecord.Record(ctx, s.outbox, events.WorkflowDefaultChanged, id, eventrecord.Data{"previous_id": previous})
	})
	if err != nil {
		return nil, fmt.Errorf("setDefaultWorkflow: %w", err)
	}
	return w, nil
}

// ensure is the shop's workflows, the standard one stored first if there
// are none.
func (s *Service) ensure(ctx context.Context) ([]workflows.Workflow, error) {
	all, err := s.repo.List(ctx)
	if err != nil || len(all) > 0 {
		return all, err
	}
	standard := workflows.Standard(tenant.IDFromContext(ctx))
	standard.CreatedAt, standard.UpdatedAt = s.now(), s.now()
	if err := s.create(ctx, &standard); err != nil {
		return nil, err
	}
	return []workflows.Workflow{standard}, nil
}

func (s *Service) create(ctx context.Context, w *workflows.Workflow) error {
	if err := s.repo.Create(ctx, w); err != nil {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.WorkflowCreated, w.ID,
		eventrecord.Data{"name": w.Name, "payment_term_days": w.PaymentTermDays, "number_format": string(w.NumberFormat), "is_default": w.IsDefault,
			"reminders_on": w.Reminders.On})
}

// taken reports another workflow than id named name, regardless of case.
func taken(all []workflows.Workflow, name, id string) bool {
	for _, w := range all {
		if w.ID != id && strings.EqualFold(w.Name, name) {
			return true
		}
	}
	return false
}

// languages lists the languages with a text of their own.
func languages(texts map[string]string) string {
	out := make([]string, 0, len(texts))
	for l := range texts {
		out = append(out, l)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}
