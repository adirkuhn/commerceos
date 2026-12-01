package workflows_test

import (
	"context"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appworkflows "github.com/adirkuhn/commerceos/application/workflows"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func mockDB(t *testing.T, n int) *gorm.DB {
	t.Helper()
	conn, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	require.NoError(t, err)
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < n; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	return db
}

type stubRepo struct {
	byID map[string]*workflows.Workflow
	next int
}

func newRepo() *stubRepo { return &stubRepo{byID: map[string]*workflows.Workflow{}} }

func (r *stubRepo) List(context.Context) ([]workflows.Workflow, error) {
	out := []workflows.Workflow{}
	for _, w := range r.byID {
		out = append(out, *w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
func (r *stubRepo) Get(_ context.Context, id string) (*workflows.Workflow, error) {
	w, ok := r.byID[id]
	if !ok {
		return nil, workflows.ErrNotFound
	}
	cp := *w
	return &cp, nil
}
func (r *stubRepo) Create(_ context.Context, w *workflows.Workflow) error {
	r.next++
	w.ID = fmt.Sprintf("w-%d", r.next)
	cp := *w
	r.byID[w.ID] = &cp
	return nil
}
func (r *stubRepo) Update(_ context.Context, w *workflows.Workflow) error {
	cp := *w
	r.byID[w.ID] = &cp
	return nil
}
func (r *stubRepo) Delete(_ context.Context, id string) error {
	delete(r.byID, id)
	return nil
}
func (r *stubRepo) SetDefault(_ context.Context, id string) error {
	for _, w := range r.byID {
		w.IsDefault = w.ID == id
	}
	return nil
}

func ctx() context.Context { return tenant.WithTenantID(context.Background(), "t-1") }

func TestList_storesTheStandardWorkflowOnce(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appworkflows.NewService(mockDB(t, 3), repo, outbox)

	stored, err := svc.Stored(ctx())
	require.NoError(t, err)
	assert.Empty(t, stored, "reading does not store it")

	first, err := svc.List(ctx())
	require.NoError(t, err)
	again, err := svc.List(ctx())
	require.NoError(t, err)

	require.Len(t, first, 1)
	assert.Equal(t, "Standard", first[0].Name)
	assert.True(t, first[0].IsDefault)
	assert.Equal(t, 14, first[0].PaymentTermDays)
	assert.Equal(t, first, again)
	assert.Equal(t, []string{"settings.invoice_workflow.created"}, outbox.Subjects())
}

func TestCreate_nextToTheStandard(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appworkflows.NewService(mockDB(t, 2), repo, outbox)

	w, err := svc.Create(ctx(), workflows.Input{Name: "Wholesale", PaymentTermDays: 30, PaymentTexts: map[string]string{"en": "Pay {amount}."}})
	require.NoError(t, err)
	_, err = svc.Create(ctx(), workflows.Input{Name: "WHOLESALE"})

	assert.ErrorIs(t, err, workflows.ErrNameTaken)
	assert.False(t, w.IsDefault)
	assert.Len(t, repo.byID, 2, "the standard one was stored first")
	e := outbox.Events[1]
	assert.Equal(t, map[string]any{"name": "Wholesale", "payment_term_days": float64(30), "number_format": "{year}-{number:4}", "is_default": false,
		"reminders_on": false}, e.Data())
}

func TestUpdate(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appworkflows.NewService(mockDB(t, 4), repo, outbox)
	w, err := svc.Create(ctx(), workflows.Input{Name: "Wholesale", PaymentTermDays: 30})
	require.NoError(t, err)

	got, err := svc.Update(ctx(), w.ID, workflows.Input{Name: "Trade", PaymentTermDays: 45, NumberFormat: "T{number}", PaymentTexts: map[string]string{"nl": "Betaal {amount}.", "en": "Pay."}})
	require.NoError(t, err)
	_, err = svc.Update(ctx(), w.ID, workflows.Input{Name: "standard"})
	assert.ErrorIs(t, err, workflows.ErrNameTaken)
	_, err = svc.Update(ctx(), w.ID, workflows.Input{Name: "Trade", PaymentTexts: map[string]string{"en": "{nope}"}})
	assert.ErrorIs(t, err, workflows.ErrUnknownPlaceholder)

	assert.Equal(t, "Trade", got.Name)
	assert.Equal(t, map[string][2]any{"name": {"Wholesale", "Trade"}, "payment_term_days": {float64(30), float64(45)},
		"number_format": {"{year}-{number:4}", "T{number}"}, "payment_text_languages": {"", "en,nl"}}, outbox.Events[2].Changes())
}

func TestDefaultAndDelete(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appworkflows.NewService(mockDB(t, 6), repo, outbox)
	w, err := svc.Create(ctx(), workflows.Input{Name: "Wholesale"})
	require.NoError(t, err)
	all, err := svc.List(ctx())
	require.NoError(t, err)
	standard := all[0]
	require.Equal(t, "Standard", standard.Name)

	got, err := svc.SetDefault(ctx(), w.ID)
	require.NoError(t, err)
	assert.True(t, got.IsDefault)
	assert.ErrorIs(t, svc.Delete(ctx(), w.ID), workflows.ErrDefaultNotDeleted)
	require.NoError(t, svc.Delete(ctx(), standard.ID))
	assert.ErrorIs(t, svc.Delete(ctx(), standard.ID), workflows.ErrNotFound)

	assert.Equal(t, []string{"settings.invoice_workflow.created", "settings.invoice_workflow.created",
		"settings.invoice_workflow.default_changed", "settings.invoice_workflow.deleted"}, outbox.Subjects())
	assert.Equal(t, map[string]any{"previous_id": standard.ID}, outbox.Events[2].Data())
}

// counters is the next number of each series.
type counters map[string]int

func (c counters) PeekNumber(_ context.Context, format string, year int) (int, error) {
	return c[fmt.Sprintf("%s|%d", format, year)] + 1, nil
}

func TestNextNumber(t *testing.T) {
	svc := appworkflows.NewService(mockDB(t, 3), newRepo(), &eventrecordtest.Outbox{}).
		WithNumbers(counters{"{year}-{number:4}|2026": 41, "T{number}|0": 6}).
		WithClock(func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) })

	got, err := svc.NextNumber(ctx(), " {year}-{number:4} ")
	require.NoError(t, err)
	assert.Equal(t, "2026-0042", got)

	got, err = svc.NextNumber(ctx(), "T{number}")
	require.NoError(t, err)
	assert.Equal(t, "T7", got, "a series that runs on across years")

	got, err = svc.NextNumber(ctx(), "N{year}{number:3}")
	require.NoError(t, err)
	assert.Equal(t, "N2026001", got, "a new series starts at one")

	_, err = svc.NextNumber(ctx(), "{year}")
	assert.ErrorIs(t, err, workflows.ErrInvalidNumberFormat)
}

func TestUpdate_reminders(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appworkflows.NewService(mockDB(t, 2), repo, outbox)
	w, err := svc.Create(ctx(), workflows.Input{Name: "Wholesale", PaymentTermDays: 30})
	require.NoError(t, err)

	on := workflows.Reminders{On: true, ReminderSchedule: invoices.ReminderSchedule{FirstAfterDays: 3, RepeatDays: 7, Max: 4}}
	got, err := svc.Update(ctx(), w.ID, workflows.Input{Name: "Wholesale", PaymentTermDays: 30, Reminders: &on,
		ReminderSubjects: map[string]string{"nl": "Herinnering"}, ReminderBodies: map[string]string{"en": "Late by {days_overdue} days."}})

	require.NoError(t, err)
	assert.Equal(t, on, got.Reminders)
	assert.Equal(t, map[string][2]any{"reminders_on": {false, true}, "reminder_first_days": {float64(7), float64(3)},
		"reminder_repeat_days": {float64(14), float64(7)}, "reminder_max": {float64(3), float64(4)},
		"reminder_subject_languages": {"", "nl"}, "reminder_text_languages": {"", "en"}}, outbox.Events[2].Changes(),
		"which languages have their own text, not the texts")
}

func TestSetPaymentText(t *testing.T) {
	repo, outbox := newRepo(), &eventrecordtest.Outbox{}
	svc := appworkflows.NewService(mockDB(t, 4), repo, outbox)
	w, err := svc.Create(ctx(), workflows.Input{Name: "Wholesale", PaymentTermDays: 30, PaymentTexts: map[string]string{"en": "Pay {amount}."}})
	require.NoError(t, err)

	got, err := svc.SetPaymentText(ctx(), w.ID, "nl", "Betaal {amount} vóór {due_date}.")
	require.NoError(t, err)
	_, err = svc.SetPaymentText(ctx(), w.ID, "nl", "Betaal {bedrag}")
	assert.ErrorIs(t, err, workflows.ErrUnknownPlaceholder)

	assert.Equal(t, "Betaal {amount} vóór {due_date}.", got.PaymentText("nl"))
	stored, _ := repo.Get(ctx(), w.ID)
	assert.Equal(t, map[string]string{"en": "Pay {amount}.", "nl": "Betaal {amount} vóór {due_date}."}, stored.PaymentTexts)
	assert.Equal(t, "Wholesale", stored.Name, "the rest stays")
	assert.Equal(t, 30, stored.PaymentTermDays)
	last := outbox.Events[len(outbox.Events)-1]
	assert.Equal(t, "settings.invoice_workflow.updated", last.Subject)
	assert.Equal(t, map[string][2]any{"payment_text_languages": {"en", "en,nl"}}, last.Changes(), "which languages, not the wording")
}

func TestSetPaymentText_unknownWorkflow(t *testing.T) {
	svc := appworkflows.NewService(mockDB(t, 1), newRepo(), &eventrecordtest.Outbox{})

	_, err := svc.SetPaymentText(ctx(), "nope", "en", "Pay.")

	assert.ErrorIs(t, err, workflows.ErrNotFound)
}
