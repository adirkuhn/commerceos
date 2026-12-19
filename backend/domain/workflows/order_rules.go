package workflows

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
)

var (
	ErrRuleNotFound        = errs.New("ORDER_RULE_NOT_FOUND", "order rule not found")
	ErrRuleNameRequired    = errs.New("ORDER_RULE_NAME_REQUIRED", "a rule needs a name")
	ErrRuleNameTooLong     = errs.New("ORDER_RULE_NAME_TOO_LONG", "a rule's name can be at most 80 characters")
	ErrRuleNameTaken       = errs.New("ORDER_RULE_NAME_TAKEN", "another rule already has this name")
	ErrRuleUnknownSource   = errs.New("ORDER_RULE_UNKNOWN_CHANNEL", "a rule names a channel that does not exist")
	ErrRuleInvalidStatus   = errs.New("ORDER_RULE_INVALID_STATUS", "a rule starts when an order is processing, on hold, shipped or completed")
	ErrRuleInvalidAction   = errs.New("ORDER_RULE_INVALID_ACTION", "a rule makes a draft or issues the invoice")
	ErrRuleEmailNeedsIssue = errs.New("ORDER_RULE_EMAIL_NEEDS_ISSUE", "only an issued invoice can be emailed")
	ErrRuleBadPayment      = errs.New("ORDER_RULE_INVALID_PAYMENT_METHOD", "a payment method is one line of at most 100 characters")
	// ErrRulePaymentAccountNotFound: a rule picks an account that is not
	// the shop's.
	ErrRulePaymentAccountNotFound = errs.New("ORDER_RULE_PAYMENT_ACCOUNT_NOT_FOUND", "that account does not exist")
	ErrRuleSettleNeedsIssue       = errs.New("ORDER_RULE_SETTLE_NEEDS_ISSUE", "only an issued invoice can be paid")
	// ErrRuleEmailNeedsSettle: an emailed invoice of a paid order must
	// record its payment, or it asks the customer to pay again (#205).
	ErrRuleEmailNeedsSettle = errs.New("ORDER_RULE_EMAIL_NEEDS_SETTLE", "a rule that emails the invoice must also record the checkout payment")
)

const maxRuleName = 80

// RuleAction is what an order rule does with the invoice it makes.
type RuleAction string

const (
	// RuleDraft leaves the invoice a draft for the shop to check.
	RuleDraft RuleAction = "draft"
	// RuleIssue issues it under the workflow's number series.
	RuleIssue RuleAction = "issue"
)

// RuleStatuses are the order statuses a rule can start on: the ones where
// the sale stands.
var RuleStatuses = []oms.SalesOrderStatus{
	oms.SalesOrderStatusProcessing, oms.SalesOrderStatusOnHold, oms.SalesOrderStatusAwaitingPayment,
	oms.SalesOrderStatusShipped, oms.SalesOrderStatusCompleted,
}

// RuleSources are the channels an order can come in through.
var RuleSources = []oms.SalesOrderSource{
	oms.SalesOrderSourcePOS, oms.SalesOrderSourceManual, oms.SalesOrderSourceWooCommerce,
	oms.SalesOrderSourceBol, oms.SalesOrderSourceWhatsApp, oms.SalesOrderSourceInternal,
}

// OrderRule turns orders into invoices under its workflow: an order from
// one of Sources (empty is any), paid a way the rule picks (none picked is
// any), that
// reaches TriggerStatus gets an invoice -- a draft, or issued and, when
// Settle, paid when the order was, and when SendEmail, emailed to the
// customer.
type OrderRule struct {
	ID         string
	TenantID   string
	WorkflowID string
	Name       string
	Enabled    bool
	Sources    []oms.SalesOrderSource
	// The ways of paying the rule picks, by the shop's payment methods
	// (domain/paymentmethods): their codes, their kinds, the accounts their
	// money goes to, or every method paid at checkout (paid into an
	// account). Any one is enough; none picked is any.
	PaymentMethods  []string
	PaymentKinds    []string
	PaymentAccounts []string
	PaidAtCheckout  bool
	TriggerStatus   oms.SalesOrderStatus
	Action          RuleAction
	// SendEmail needs Settle: an emailed invoice of a paid order says it
	// was paid. Only rows saved before #205 can have it without.
	SendEmail bool
	// Settle records the payment of a paid order on the invoice, booked
	// on the financial account of its payment method (RuleSettings), as
	// at a till the sale is paid when it is made.
	Settle bool
	// HoldZeroVAT keeps an invoice the rule would issue as a draft when a
	// line was expected to carry VAT and carries none (0% or no code; see
	// invoices.Invoice.ZeroRatedLines): such a line is nearly always a
	// channel's missing tax setting. Lines at a code zero-rated on purpose
	// (export, reverse charge, exempt) never hold it.
	HoldZeroVAT bool
	// ActiveFrom is the day the rule was last turned on; orders made
	// before it are left alone, so turning a rule on never invoices the
	// past.
	ActiveFrom *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// RuleInput is a rule's editable content.
type RuleInput struct {
	Name            string
	Enabled         bool
	Sources         []string
	PaymentMethods  []string
	PaymentKinds    []string
	PaymentAccounts []string
	PaidAtCheckout  bool
	TriggerStatus   string
	Action          string
	SendEmail       bool
	Settle          bool
	HoldZeroVAT     bool
}

// NewOrderRule makes a rule for a workflow.
func NewOrderRule(tenantID, workflowID string, in RuleInput, now time.Time) (*OrderRule, error) {
	r := &OrderRule{TenantID: tenantID, WorkflowID: workflowID, CreatedAt: now}
	if err := r.Revise(in, now); err != nil {
		return nil, err
	}
	return r, nil
}

// Revise replaces the rule's content; turning it on starts it today. On an
// invalid input the rule is left as it was.
func (r *OrderRule) Revise(in RuleInput, now time.Time) error {
	name := strings.TrimSpace(in.Name)
	switch {
	case name == "":
		return ErrRuleNameRequired
	case utf8.RuneCountInString(name) > maxRuleName:
		return ErrRuleNameTooLong
	}
	sources := []oms.SalesOrderSource{}
	for _, s := range in.Sources {
		src := oms.SalesOrderSource(strings.TrimSpace(s))
		if !slices.Contains(RuleSources, src) {
			return ErrRuleUnknownSource
		}
		if !slices.Contains(sources, src) {
			sources = append(sources, src)
		}
	}
	methods := []string{}
	for _, m := range in.PaymentMethods {
		m = strings.TrimSpace(m)
		if !validPaymentMethod(m) {
			return ErrRuleBadPayment
		}
		if !slices.Contains(methods, m) {
			methods = append(methods, m)
		}
	}
	kinds := []string{}
	for _, k := range in.PaymentKinds {
		k = strings.TrimSpace(k)
		if !slices.Contains(paymentmethods.Kinds, paymentmethods.Kind(k)) {
			return ErrRuleBadPayment
		}
		if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	accounts := []string{}
	for _, a := range in.PaymentAccounts {
		a = strings.TrimSpace(a)
		if a == "" {
			return ErrRuleBadPayment
		}
		if !slices.Contains(accounts, a) {
			accounts = append(accounts, a)
		}
	}
	status := oms.SalesOrderStatus(in.TriggerStatus)
	if !slices.Contains(RuleStatuses, status) {
		return ErrRuleInvalidStatus
	}
	action := RuleAction(in.Action)
	if action != RuleDraft && action != RuleIssue {
		return ErrRuleInvalidAction
	}
	if in.SendEmail && action != RuleIssue {
		return ErrRuleEmailNeedsIssue
	}
	if in.Settle && action != RuleIssue {
		return ErrRuleSettleNeedsIssue
	}
	if in.SendEmail && !in.Settle {
		return ErrRuleEmailNeedsSettle
	}
	if in.Enabled && (!r.Enabled || r.ActiveFrom == nil) {
		day := dayOf(now)
		r.ActiveFrom = &day
	}
	r.Name, r.Enabled, r.Sources, r.PaymentMethods = name, in.Enabled, sources, methods
	r.PaymentKinds, r.PaymentAccounts, r.PaidAtCheckout = kinds, accounts, in.PaidAtCheckout
	r.TriggerStatus, r.Action, r.SendEmail, r.Settle, r.UpdatedAt = status, action, in.SendEmail, in.Settle, now
	r.HoldZeroVAT = in.HoldZeroVAT
	return nil
}

// OrderFacts is what a rule looks at on an order.
type OrderFacts struct {
	Source        oms.SalesOrderSource
	PaymentMethod string
	// PaymentKind and PaymentAccountID are the shop's for the order's
	// payment method in its channel; "" when not set.
	PaymentKind      string
	PaymentAccountID string
	Status           oms.SalesOrderStatus
	CreatedAt        time.Time
}

// Matches reports whether the rule invoices the order now.
func (r OrderRule) Matches(o OrderFacts) bool {
	if !r.Enabled || r.ActiveFrom == nil || o.Status != r.TriggerStatus {
		return false
	}
	if dayOf(o.CreatedAt).Before(*r.ActiveFrom) {
		return false
	}
	if len(r.Sources) > 0 && !slices.Contains(r.Sources, o.Source) {
		return false
	}
	return r.paidAs(o)
}

// paidAs reports whether the order was paid a way the rule picks.
func (r OrderRule) paidAs(o OrderFacts) bool {
	if len(r.PaymentMethods) == 0 && len(r.PaymentKinds) == 0 && len(r.PaymentAccounts) == 0 && !r.PaidAtCheckout {
		return true
	}
	switch {
	case slices.ContainsFunc(r.PaymentMethods, func(m string) bool { return strings.EqualFold(m, strings.TrimSpace(o.PaymentMethod)) }):
		return true
	case o.PaymentKind != "" && slices.Contains(r.PaymentKinds, o.PaymentKind):
		return true
	case o.PaymentAccountID != "" && (r.PaidAtCheckout || slices.Contains(r.PaymentAccounts, o.PaymentAccountID)):
		return true
	}
	return false
}

// FirstMatch is the first of rules (oldest first) that invoices the order.
func FirstMatch(rules []OrderRule, o OrderFacts) (OrderRule, bool) {
	for _, r := range rules {
		if r.Matches(o) {
			return r, true
		}
	}
	return OrderRule{}, false
}

func dayOf(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// RuleRepository stores order rules, in the tenant's transaction.
type RuleRepository interface {
	// ListRules is a workflow's rules, oldest first; "" lists every
	// workflow's.
	ListRules(ctx context.Context, workflowID string) ([]OrderRule, error)
	// EnabledRules is the shop's rules that are on, oldest first.
	EnabledRules(ctx context.Context) ([]OrderRule, error)
	GetRule(ctx context.Context, id string) (*OrderRule, error)
	CreateRule(ctx context.Context, r *OrderRule) error
	UpdateRule(ctx context.Context, r *OrderRule) error
	DeleteRule(ctx context.Context, id string) error
}

// PaymentMethod is one way the shop's orders were paid, as orders store it
// (Code) and name it (Title): what a rule can pick from.
type PaymentMethod struct {
	Code  string
	Title string
}

// validPaymentMethod is a payment method as orders store it: one line of
// at most 100 characters.
func validPaymentMethod(m string) bool {
	return m != "" && utf8.RuneCountInString(m) <= 100 && !strings.ContainsAny(m, "\r\n")
}
