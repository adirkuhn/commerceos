package workflows_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genworkflows "github.com/adirkuhn/commerceos/api/workflows"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/domain/workflows"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/workflows"
)

func init() { gin.SetMode(gin.TestMode) }

var stamp = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

type stub struct {
	gotPick  *string
	gotID    string
	gotInput workflows.Input
	gotText  [2]string
	out      *workflows.Workflow
	err      error
}

func (s *stub) List(context.Context) ([]workflows.Workflow, error) {
	if s.out == nil {
		return nil, s.err
	}
	return []workflows.Workflow{*s.out}, s.err
}
func (s *stub) Get(_ context.Context, id string) (*workflows.Workflow, error) {
	s.gotID = id
	return s.out, s.err
}
func (s *stub) Create(_ context.Context, in workflows.Input) (*workflows.Workflow, error) {
	s.gotInput = in
	return s.out, s.err
}
func (s *stub) Update(_ context.Context, id string, in workflows.Input) (*workflows.Workflow, error) {
	s.gotID, s.gotInput = id, in
	return s.out, s.err
}
func (s *stub) Delete(_ context.Context, id string) error {
	s.gotID = id
	return s.err
}
func (s *stub) SetDefault(_ context.Context, id string) (*workflows.Workflow, error) {
	s.gotID = id
	return s.out, s.err
}
func (s *stub) SetPaymentText(_ context.Context, id, lang, text string) (*workflows.Workflow, error) {
	s.gotID, s.gotText = id, [2]string{text, lang}
	return s.out, s.err
}
func (s *stub) SetSenderIdentity(_ context.Context, id string, identityID *string) (*workflows.Workflow, error) {
	s.gotID, s.gotPick = id, identityID
	return s.out, s.err
}
func (s *stub) NextNumber(_ context.Context, format string) (string, error) {
	s.gotText = [2]string{format, ""}
	return "next: " + format, s.err
}
func (s *stub) SamplePaymentText(_ context.Context, text, lang string) (string, error) {
	s.gotText = [2]string{text, lang}
	return "filled: " + text, s.err
}

func (s *stub) SampleReminderText(_ context.Context, text, lang string) (string, error) {
	s.gotText = [2]string{text, lang}
	return "reminder: " + text, s.err
}

func serve(t *testing.T, s *stub, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	spec, err := genworkflows.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	genworkflows.RegisterHandlers(g, handler.NewHandler(s, s))
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func trade() *workflows.Workflow {
	return &workflows.Workflow{ID: "wf-1", Name: "Trade", PaymentTermDays: 30, NumberFormat: "T{number}", PaymentTexts: map[string]string{"nl": "Betaal {amount}."},
		Reminders:        workflows.Reminders{On: true, ReminderSchedule: invoices.ReminderSchedule{FirstAfterDays: 5, RepeatDays: 10, Max: 2}},
		ReminderSubjects: map[string]string{"nl": "Herinnering {invoice_number}"}, ReminderBodies: map[string]string{"en": "Still {unpaid}."},
		EmailSubjects: map[string]string{"en": "Invoice {invoice_number}"}, EmailBodies: map[string]string{},
		PaidPaymentTexts: map[string]string{"nl": "Al betaald."}, PaidEmailSubjects: map[string]string{}, PaidEmailBodies: map[string]string{"en": "Paid, thanks."},
		Quotes: workflows.StandardQuoteSettings, QuoteEmailSubjects: map[string]string{"nl": "Offerte {quote_number}"}, QuoteEmailBodies: map[string]string{},
		CreatedAt: stamp, UpdatedAt: stamp}
}

func TestCreateWorkflow(t *testing.T) {
	s := &stub{out: trade()}

	w := serve(t, s, http.MethodPost, "/api/v1/invoice-workflows", `{"reminders":null,"reminder_subjects":null,"reminder_texts":null,"email_subjects":null,"email_texts":null,"quotes":null,"quote_email_subjects":null,"quote_email_texts":null,"name":"Trade","payment_term_days":30,"number_format":"T{number}","payment_texts":{"nl":"Betaal {amount}."}}`)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, workflows.Input{Name: "Trade", PaymentTermDays: 30, NumberFormat: "T{number}", PaymentTexts: map[string]string{"nl": "Betaal {amount}."}}, s.gotInput)
	std := func(text func(string) string) string {
		return fmt.Sprintf(`{"en":%q,"nl":%q,"pt-BR":%q}`, text("en"), text("nl"), text("pt-BR"))
	}
	assert.JSONEq(t, fmt.Sprintf(`{"data":{"id":"wf-1","name":"Trade","payment_term_days":30,"number_format":"T{number}","payment_texts":{"nl":"Betaal {amount}."},
		"standard_payment_texts":%s,"reminders":{"on":true,"first_after_days":5,"repeat_days":10,"max":2},
		"reminder_subjects":{"nl":"Herinnering {invoice_number}"},"reminder_texts":{"en":"Still {unpaid}."},
		"standard_reminder_subjects":%s,"standard_reminder_texts":%s,
		"email_subjects":{"en":"Invoice {invoice_number}"},"email_texts":{},"standard_email_subjects":%s,"standard_email_texts":%s,"is_default":false,"sender_identity_id":null,
		"paid_payment_texts":{"nl":"Al betaald."},"paid_email_subjects":{},"paid_email_texts":{"en":"Paid, thanks."},
		"standard_paid_payment_texts":%s,"standard_paid_email_subjects":%s,"standard_paid_email_texts":%s,
		"quotes":{"signing":false,"link_days":30,"shop_signs_first":false,"auto_order":false,"order_warehouse_id":null},
		"quote_email_subjects":{"nl":"Offerte {quote_number}"},"quote_email_texts":{},"standard_quote_email_subjects":%s,"standard_quote_email_texts":%s,
		"created_at":"2026-12-01T09:00:00Z","updated_at":"2026-12-01T09:00:00Z"}}`,
		std(workflows.StandardPaymentText), std(workflows.StandardReminderSubject), std(workflows.StandardReminderBody),
		std(workflows.StandardEmailSubject), std(workflows.StandardEmailBody),
		std(workflows.StandardPaidPaymentText), std(workflows.StandardPaidEmailSubject), std(workflows.StandardPaidEmailBody),
		std(workflows.Standard("").QuoteEmailSubject), std(workflows.Standard("").QuoteEmailBody)), w.Body.String())
}

func TestCreateWorkflow_withQuotes(t *testing.T) {
	s := &stub{out: trade()}

	w := serve(t, s, http.MethodPost, "/api/v1/invoice-workflows", `{"number_format":null,"reminders":null,"reminder_subjects":null,"reminder_texts":null,"email_subjects":null,"email_texts":null,"name":"Trade","payment_term_days":30,"payment_texts":{},
		"quotes":{"signing":true,"link_days":14,"shop_signs_first":true,"auto_order":true,"order_warehouse_id":"wh-1"},
		"quote_email_subjects":{"nl":"Offerte {quote_number}"},"quote_email_texts":{"en":"See {link}"}}`)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	wh := "wh-1"
	assert.Equal(t, &workflows.QuoteSettings{Signing: true, LinkDays: 14, ShopSignsFirst: true, AutoOrder: true, OrderWarehouseID: &wh}, s.gotInput.Quotes)
	assert.Equal(t, map[string]string{"nl": "Offerte {quote_number}"}, s.gotInput.QuoteEmailSubjects)
	assert.Equal(t, map[string]string{"en": "See {link}"}, s.gotInput.QuoteEmailBodies)
	assert.Equal(t, http.StatusBadRequest, serve(t, s, http.MethodPost, "/api/v1/invoice-workflows",
		`{"number_format":null,"reminders":null,"reminder_subjects":null,"reminder_texts":null,"email_subjects":null,"email_texts":null,"quote_email_subjects":null,"quote_email_texts":null,"name":"T","payment_term_days":1,"payment_texts":{},"quotes":{"signing":true,"link_days":400,"shop_signs_first":false,"auto_order":false,"order_warehouse_id":null}}`).Code,
		"the contract bounds the link's days")
	s.err = workflows.ErrQuoteOrderWarehouse
	assert.Equal(t, http.StatusUnprocessableEntity, serve(t, s, http.MethodPost, "/api/v1/invoice-workflows", `{"number_format":null,"reminders":null,"reminder_subjects":null,"reminder_texts":null,"email_subjects":null,"email_texts":null,"quotes":null,"quote_email_subjects":null,"quote_email_texts":null,"name":"T","payment_term_days":1,"payment_texts":{}}`).Code)
}

func TestCreateWorkflow_withPaidTexts(t *testing.T) {
	s := &stub{out: trade()}

	w := serve(t, s, http.MethodPost, "/api/v1/invoice-workflows", `{"number_format":null,"reminders":null,"reminder_subjects":null,"reminder_texts":null,"email_subjects":null,"email_texts":null,"quotes":null,"quote_email_subjects":null,"quote_email_texts":null,"name":"Trade","payment_term_days":30,"payment_texts":{},
		"paid_payment_texts":{"nl":"Al betaald."},"paid_email_subjects":{"en":"Paid invoice {invoice_number}"},"paid_email_texts":{"pt-BR":"Fatura paga."}}`)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, map[string]string{"nl": "Al betaald."}, s.gotInput.PaidPaymentTexts)
	assert.Equal(t, map[string]string{"en": "Paid invoice {invoice_number}"}, s.gotInput.PaidEmailSubjects)
	assert.Equal(t, map[string]string{"pt-BR": "Fatura paga."}, s.gotInput.PaidEmailBodies)
}

func TestCreateWorkflow_withReminders(t *testing.T) {
	s := &stub{out: trade()}

	w := serve(t, s, http.MethodPost, "/api/v1/invoice-workflows", `{"number_format":null,"email_subjects":null,"email_texts":null,"quotes":null,"quote_email_subjects":null,"quote_email_texts":null,"name":"Trade","payment_term_days":30,"payment_texts":{},
		"reminders":{"on":true,"first_after_days":5,"repeat_days":10,"max":2},
		"reminder_subjects":{"nl":"Herinnering {invoice_number}"},"reminder_texts":{"en":"Still {unpaid}."}}`)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, &workflows.Reminders{On: true, ReminderSchedule: invoices.ReminderSchedule{FirstAfterDays: 5, RepeatDays: 10, Max: 2}}, s.gotInput.Reminders)
	assert.Equal(t, map[string]string{"nl": "Herinnering {invoice_number}"}, s.gotInput.ReminderSubjects)
	assert.Equal(t, map[string]string{"en": "Still {unpaid}."}, s.gotInput.ReminderBodies)
	w = serve(t, s, http.MethodPost, "/api/v1/invoice-workflows", `{"number_format":null,"reminders":null,"reminder_subjects":null,"reminder_texts":null,"quotes":null,"quote_email_subjects":null,"quote_email_texts":null,"name":"Trade","payment_term_days":30,"payment_texts":{},
		"email_subjects":{"nl":"Factuur {invoice_number}"},"email_texts":{"en":"Hello {customer}"}}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, map[string]string{"nl": "Factuur {invoice_number}"}, s.gotInput.EmailSubjects)
	assert.Equal(t, map[string]string{"en": "Hello {customer}"}, s.gotInput.EmailBodies)
	assert.Equal(t, http.StatusBadRequest, serve(t, s, http.MethodPost, "/api/v1/invoice-workflows",
		`{"number_format":null,"reminder_subjects":null,"reminder_texts":null,"email_subjects":null,"email_texts":null,"quotes":null,"quote_email_subjects":null,"quote_email_texts":null,"name":"T","payment_term_days":1,"payment_texts":{},"reminders":{"on":true,"first_after_days":5,"repeat_days":10,"max":11}}`).Code,
		"the contract refuses more than ten")
}

func TestWorkflowRoutes(t *testing.T) {
	s := &stub{out: trade()}

	assert.Equal(t, http.StatusOK, serve(t, s, http.MethodGet, "/api/v1/invoice-workflows", "").Code)
	assert.Equal(t, http.StatusOK, serve(t, s, http.MethodGet, "/api/v1/invoice-workflows/wf-1", "").Code)
	assert.Equal(t, http.StatusOK, serve(t, s, http.MethodPut, "/api/v1/invoice-workflows/wf-1", `{"number_format":null,"reminders":null,"reminder_subjects":null,"reminder_texts":null,"email_subjects":null,"email_texts":null,"paid_payment_texts":null,"paid_email_subjects":null,"paid_email_texts":null,"quotes":null,"quote_email_subjects":null,"quote_email_texts":null,"name":"T","payment_term_days":1,"payment_texts":{}}`).Code)
	assert.Equal(t, http.StatusBadRequest, serve(t, s, http.MethodPut, "/api/v1/invoice-workflows/wf-1", `{"number_format":null,"reminders":null,"reminder_subjects":null,"reminder_texts":null,"email_subjects":null,"email_texts":null,"quotes":null,"quote_email_subjects":null,"quote_email_texts":null,"name":"T","payment_term_days":1,"payment_texts":{}}`).Code,
		"a PUT sends the whole record, the paid texts too")
	assert.Equal(t, http.StatusOK, serve(t, s, http.MethodPut, "/api/v1/invoice-workflows/wf-1/default", "").Code)
	assert.Equal(t, "wf-1", s.gotID)
	assert.Equal(t, http.StatusNoContent, serve(t, s, http.MethodDelete, "/api/v1/invoice-workflows/wf-1", "").Code)
}

func TestSampleWorkflowText(t *testing.T) {
	s := &stub{}

	w := serve(t, s, http.MethodPost, "/api/v1/invoice-workflows/sample", `{"text":"Pay {amount}","language":"nl"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, [2]string{"Pay {amount}", "nl"}, s.gotText)
	assert.JSONEq(t, `{"data":{"text":"filled: Pay {amount}"}}`, w.Body.String())

	w = serve(t, s, http.MethodPost, "/api/v1/invoice-workflows/sample", `{"text":"{reminder_count}","language":"en","kind":"reminder"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"text":"reminder: {reminder_count}"}}`, w.Body.String())
}

func TestNextWorkflowNumber(t *testing.T) {
	s := &stub{}

	w := serve(t, s, http.MethodGet, "/api/v1/invoice-workflows/next-number?format=T%7Bnumber%7D", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "T{number}", s.gotText[0])
	assert.JSONEq(t, `{"data":{"number":"next: T{number}"}}`, w.Body.String())

	s.err = workflows.ErrInvalidNumberFormat
	assert.Equal(t, http.StatusUnprocessableEntity, serve(t, s, http.MethodGet, "/api/v1/invoice-workflows/next-number?format=x", "").Code)
}

func TestWorkflowErrors(t *testing.T) {
	cases := map[string]struct {
		err  error
		want int
	}{
		"gone":        {workflows.ErrNotFound, http.StatusNotFound},
		"name taken":  {workflows.ErrNameTaken, http.StatusConflict},
		"the default": {workflows.ErrDefaultNotDeleted, http.StatusConflict},
		"bad text":    {fmt.Errorf("x: %w: {amont}", workflows.ErrUnknownPlaceholder), http.StatusUnprocessableEntity},
		"reminders":   {workflows.ErrInvalidReminders, http.StatusUnprocessableEntity},
		"subject":     {workflows.ErrSubjectTooLong, http.StatusUnprocessableEntity},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := serve(t, &stub{err: tc.err}, http.MethodDelete, "/api/v1/invoice-workflows/wf-1", "")
			assert.Equal(t, tc.want, w.Code)
		})
	}
	w := serve(t, &stub{err: fmt.Errorf("x: %w: {amont}", workflows.ErrUnknownPlaceholder)}, http.MethodPost, "/api/v1/invoice-workflows",
		`{"number_format":null,"reminders":null,"reminder_subjects":null,"reminder_texts":null,"email_subjects":null,"email_texts":null,"quotes":null,"quote_email_subjects":null,"quote_email_texts":null,"name":"T","payment_term_days":1,"payment_texts":{"en":"{amont}"}}`)
	assert.JSONEq(t, `{"data":null,"error":{"code":"WORKFLOW_UNKNOWN_PLACEHOLDER","message":"the text names a value that does not exist","detail":"{amont}"}}`, w.Body.String())
	assert.Equal(t, http.StatusBadRequest, serve(t, &stub{}, http.MethodPost, "/api/v1/invoice-workflows", `{"number_format":null,"reminders":null,"reminder_subjects":null,"reminder_texts":null,"email_subjects":null,"email_texts":null,"quotes":null,"quote_email_subjects":null,"quote_email_texts":null,"name":"T","payment_term_days":400,"payment_texts":{}}`).Code,
		"the contract refuses a term past a year")
}

func TestSetWorkflowPaymentText(t *testing.T) {
	s := &stub{out: trade()}

	w := serve(t, s, http.MethodPut, "/api/v1/invoice-workflows/wf-1/payment-texts/pt-BR", `{"text":"Pague {amount}."}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "wf-1", s.gotID)
	assert.Equal(t, [2]string{"Pague {amount}.", "pt-BR"}, s.gotText)
	assert.Contains(t, w.Body.String(), `"name":"Trade"`)
}

func TestSetWorkflowPaymentText_Refused(t *testing.T) {
	assert.Equal(t, http.StatusBadRequest, serve(t, &stub{out: trade()}, http.MethodPut, "/api/v1/invoice-workflows/wf-1/payment-texts/de", `{"text":"x"}`).Code,
		"only the document languages")

	s := &stub{err: fmt.Errorf("%w: {bedrag}", workflows.ErrUnknownPlaceholder)}
	w := serve(t, s, http.MethodPut, "/api/v1/invoice-workflows/wf-1/payment-texts/nl", `{"text":"Betaal {bedrag}"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "WORKFLOW_UNKNOWN_PLACEHOLDER")
	assert.Contains(t, w.Body.String(), "{bedrag}")

	assert.Equal(t, http.StatusNotFound, serve(t, &stub{err: workflows.ErrNotFound}, http.MethodPut, "/api/v1/invoice-workflows/x/payment-texts/en", `{"text":"x"}`).Code)
}

func TestSetWorkflowSenderIdentity(t *testing.T) {
	out := trade()
	pick := "8f8a4f2e-3c55-4a5e-9d6b-2a1f4b7c9e01"
	out.SenderIdentityID = &pick
	s := &stub{out: out}

	w := serve(t, s, http.MethodPut, "/api/v1/invoice-workflows/wf-1/sender-identity", `{"sender_identity_id":"`+pick+`"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "wf-1", s.gotID)
	assert.Equal(t, &pick, s.gotPick)
	assert.Contains(t, w.Body.String(), `"sender_identity_id":"`+pick+`"`)

	w = serve(t, s, http.MethodPut, "/api/v1/invoice-workflows/wf-1/sender-identity", `{"sender_identity_id":null}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Nil(t, s.gotPick, "the company profile")

	assert.Equal(t, http.StatusUnprocessableEntity, serve(t, s, http.MethodPut, "/api/v1/invoice-workflows/wf-1/sender-identity", `{"sender_identity_id":"nope"}`).Code)
	assert.Equal(t, http.StatusBadRequest, serve(t, s, http.MethodPut, "/api/v1/invoice-workflows/wf-1/sender-identity", `{}`).Code)
}

func TestSetWorkflowSenderIdentity_refused(t *testing.T) {
	pick := `{"sender_identity_id":"8f8a4f2e-3c55-4a5e-9d6b-2a1f4b7c9e01"}`
	for err, code := range map[error]int{
		senders.ErrArchived:   http.StatusUnprocessableEntity,
		senders.ErrNotFound:   http.StatusUnprocessableEntity,
		workflows.ErrNotFound: http.StatusNotFound,
	} {
		w := serve(t, &stub{err: err}, http.MethodPut, "/api/v1/invoice-workflows/wf-1/sender-identity", pick)
		assert.Equal(t, code, w.Code, err.Error())
	}
	w := serve(t, &stub{err: senders.ErrArchived}, http.MethodPut, "/api/v1/invoice-workflows/wf-1/sender-identity", pick)
	assert.Contains(t, w.Body.String(), "SENDER_IDENTITY_ARCHIVED")
}
