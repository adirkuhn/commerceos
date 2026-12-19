package workflows_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genworkflows "github.com/adirkuhn/commerceos/api/workflows"
	appworkflows "github.com/adirkuhn/commerceos/application/workflows"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/workflows"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/workflows"
)

type ruleStub struct {
	stub
	gotRule   workflows.RuleInput
	rule      *workflows.OrderRule
	ruleErr   error
	settings  workflows.RuleSettings
	gotWalkIn string
}

func (s *ruleStub) RuleSettings(context.Context) (workflows.RuleSettings, error) {
	return s.settings, s.ruleErr
}
func (s *ruleStub) SaveRuleSettings(_ context.Context, walkIn string) (workflows.RuleSettings, error) {
	s.gotWalkIn = walkIn
	return workflows.RuleSettings{WalkInName: walkIn}, s.ruleErr
}

func (s *ruleStub) Rules(_ context.Context, id string) ([]workflows.OrderRule, error) {
	s.gotID = id
	if s.rule == nil {
		return nil, s.ruleErr
	}
	return []workflows.OrderRule{*s.rule}, s.ruleErr
}
func (s *ruleStub) CreateRule(_ context.Context, id string, in workflows.RuleInput) (*workflows.OrderRule, error) {
	s.gotID, s.gotRule = id, in
	return s.rule, s.ruleErr
}
func (s *ruleStub) UpdateRule(_ context.Context, id string, in workflows.RuleInput) (*workflows.OrderRule, error) {
	s.gotID, s.gotRule = id, in
	return s.rule, s.ruleErr
}
func (s *ruleStub) DeleteRule(_ context.Context, id string) error {
	s.gotID = id
	return s.ruleErr
}
func (s *ruleStub) Options(context.Context) (appworkflows.RuleOptions, error) {
	return appworkflows.RuleOptions{Sources: workflows.RuleSources, Statuses: workflows.RuleStatuses,
		PaymentMethods: []workflows.PaymentMethod{{Code: "ideal", Title: "iDEAL"}}}, s.ruleErr
}

func serveRules(t *testing.T, s *ruleStub, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	spec, err := genworkflows.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	genworkflows.RegisterHandlers(g, handler.NewHandler(s, s).WithRules(s))
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func posRule() *workflows.OrderRule {
	day := stamp
	return &workflows.OrderRule{ID: "r-1", WorkflowID: "wf-1", Name: "POS", Enabled: true, Sources: []oms.SalesOrderSource{"pos"},
		PaymentMethods: []string{}, TriggerStatus: "completed", Action: workflows.RuleIssue, ActiveFrom: &day, CreatedAt: stamp, UpdatedAt: stamp}
}

const ruleBody = `{"name":"POS","enabled":true,"sources":["pos"],"payment_methods":[],"payment_kinds":["card_online"],"payment_accounts":["fa-1"],"paid_at_checkout":true,"trigger_status":"completed","action":"issue","send_email":false,"settle":true,"hold_zero_vat":true}`

func TestCreateOrderRule(t *testing.T) {
	s := &ruleStub{rule: posRule()}

	w := serveRules(t, s, http.MethodPost, "/api/v1/invoice-workflows/wf-1/order-rules", ruleBody)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "wf-1", s.gotID)
	assert.Equal(t, workflows.RuleInput{Name: "POS", Enabled: true, Sources: []string{"pos"}, PaymentMethods: []string{},
		PaymentKinds: []string{"card_online"}, PaymentAccounts: []string{"fa-1"}, PaidAtCheckout: true,
		TriggerStatus: "completed", Action: "issue", Settle: true, HoldZeroVAT: true}, s.gotRule)
	var got genworkflows.OrderRuleResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, "2026-12-01", got.Data.ActiveFrom.String())
	assert.False(t, got.Data.HoldZeroVat, "the stored rule's, not the request's")
}

func TestOrderRules_RefusedAtTheContract(t *testing.T) {
	w := serveRules(t, &ruleStub{}, http.MethodPost, "/api/v1/invoice-workflows/wf-1/order-rules",
		`{"name":"x","enabled":true,"sources":["amazon"],"payment_methods":[],"payment_kinds":[],"payment_accounts":[],"paid_at_checkout":false,"trigger_status":"completed","action":"issue","send_email":false,"settle":false}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = serveRules(t, &ruleStub{}, http.MethodPut, "/api/v1/order-invoice-rules/r-1",
		`{"name":"x","enabled":true,"sources":[],"payment_methods":[],"trigger_status":"completed","action":"issue","send_email":false}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, "a PUT sends every field")

	w = serveRules(t, &ruleStub{}, http.MethodPut, "/api/v1/order-invoice-rules/r-1",
		strings.Replace(ruleBody, `"card_online"`, `"gift"`, 1))
	assert.Equal(t, http.StatusBadRequest, w.Code, "a kind of payment method")

	w = serveRules(t, &ruleStub{}, http.MethodPut, "/api/v1/order-invoice-rules/r-1",
		strings.Replace(ruleBody, `,"hold_zero_vat":true`, "", 1))
	assert.Equal(t, http.StatusBadRequest, w.Code, "whether 0% lines hold the invoice is sent too")
}

func TestOrderRules_Errors(t *testing.T) {
	cases := map[error]int{workflows.ErrRuleNotFound: 404, workflows.ErrRuleNameTaken: 409, workflows.ErrRuleEmailNeedsIssue: 422,
		workflows.ErrRuleSettleNeedsIssue: 422, workflows.ErrRuleEmailNeedsSettle: 422, workflows.ErrNotFound: 404, workflows.ErrRulePaymentAccountNotFound: 422}
	for err, code := range cases {
		w := serveRules(t, &ruleStub{ruleErr: err}, http.MethodPut, "/api/v1/order-invoice-rules/r-1", ruleBody)
		assert.Equal(t, code, w.Code, err.Error())
	}
}

func TestListDeleteAndOptions(t *testing.T) {
	s := &ruleStub{rule: posRule()}
	w := serveRules(t, s, http.MethodGet, "/api/v1/invoice-workflows/wf-1/order-rules", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"trigger_status":"completed"`)

	w = serveRules(t, s, http.MethodDelete, "/api/v1/order-invoice-rules/r-1", "")
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, "r-1", s.gotID)

	w = serveRules(t, s, http.MethodGet, "/api/v1/order-invoice-rule-options", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `{"code":"ideal","title":"iDEAL"}`)
	assert.Contains(t, w.Body.String(), `"woocommerce"`)
}

func TestOrderRuleSettings(t *testing.T) {
	s := &ruleStub{settings: workflows.RuleSettings{WalkInName: "Kassaverkoop"}}

	w := serveRules(t, s, http.MethodGet, "/api/v1/order-invoice-rule-settings", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"walk_in_name":"Kassaverkoop"}}`, w.Body.String())

	w = serveRules(t, s, http.MethodPut, "/api/v1/order-invoice-rule-settings",
		`{"walk_in_name":" Till sale "}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, " Till sale ", s.gotWalkIn)

	w = serveRules(t, s, http.MethodPut, "/api/v1/order-invoice-rule-settings", `{}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, "a PUT sends every field")
}

func TestOrderRuleSettings_Errors(t *testing.T) {
	for _, err := range []error{workflows.ErrRuleWalkInNameInvalid} {
		w := serveRules(t, &ruleStub{ruleErr: err}, http.MethodPut, "/api/v1/order-invoice-rule-settings", `{"walk_in_name":""}`)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, err.Error())
		code, _, _ := errs.CodeOf(err)
		assert.Contains(t, w.Body.String(), code)
	}
}
