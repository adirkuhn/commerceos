package workflows_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genworkflows "github.com/adirkuhn/commerceos/api/workflows"
	appworkflows "github.com/adirkuhn/commerceos/application/workflows"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/workflows"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/workflows"
)

type ruleStub struct {
	stub
	gotRule workflows.RuleInput
	rule    *workflows.OrderRule
	ruleErr error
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

const ruleBody = `{"name":"POS","enabled":true,"sources":["pos"],"payment_methods":[],"trigger_status":"completed","action":"issue","send_email":false}`

func TestCreateOrderRule(t *testing.T) {
	s := &ruleStub{rule: posRule()}

	w := serveRules(t, s, http.MethodPost, "/api/v1/invoice-workflows/wf-1/order-rules", ruleBody)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "wf-1", s.gotID)
	assert.Equal(t, workflows.RuleInput{Name: "POS", Enabled: true, Sources: []string{"pos"}, PaymentMethods: []string{},
		TriggerStatus: "completed", Action: "issue"}, s.gotRule)
	var got genworkflows.OrderRuleResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, "2026-12-01", got.Data.ActiveFrom.String())
}

func TestOrderRules_RefusedAtTheContract(t *testing.T) {
	w := serveRules(t, &ruleStub{}, http.MethodPost, "/api/v1/invoice-workflows/wf-1/order-rules",
		`{"name":"x","enabled":true,"sources":["amazon"],"payment_methods":[],"trigger_status":"completed","action":"issue","send_email":false}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestOrderRules_Errors(t *testing.T) {
	cases := map[error]int{workflows.ErrRuleNotFound: 404, workflows.ErrRuleNameTaken: 409, workflows.ErrRuleEmailNeedsIssue: 422, workflows.ErrNotFound: 404}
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
