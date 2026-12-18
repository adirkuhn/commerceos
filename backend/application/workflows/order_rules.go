package workflows

import (
	"context"
	"fmt"
	"strings"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WithRules keeps the workflows' order -> invoice rules.
func (s *Service) WithRules(r workflows.RuleRepository) *Service {
	s.rules = r
	return s
}

// paymentMethods lists the payment methods the shop's orders carry.
type paymentMethods interface {
	PaymentMethods(ctx context.Context) ([]workflows.PaymentMethod, error)
}

// RuleOptions is what a rule can pick from.
type RuleOptions struct {
	Sources        []oms.SalesOrderSource
	Statuses       []oms.SalesOrderStatus
	PaymentMethods []workflows.PaymentMethod
}

// WithPaymentMethods reads the payment methods orders carry, for
// RuleOptions. Without it there are none to pick.
func (s *Service) WithPaymentMethods(p paymentMethods) *Service {
	s.methods = p
	return s
}

// Options is what a rule can pick from: the channels, the statuses it can
// start on, and the payment methods the shop's orders carry.
func (s *Service) Options(ctx context.Context) (RuleOptions, error) {
	out := RuleOptions{Sources: workflows.RuleSources, Statuses: workflows.RuleStatuses, PaymentMethods: []workflows.PaymentMethod{}}
	if s.methods == nil {
		return out, nil
	}
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out.PaymentMethods, err = s.methods.PaymentMethods(ctx)
		return err
	})
	if err != nil {
		return out, fmt.Errorf("orderRuleOptions: %w", err)
	}
	return out, nil
}

// Rules is a workflow's order -> invoice rules, oldest first.
func (s *Service) Rules(ctx context.Context, workflowID string) ([]workflows.OrderRule, error) {
	var out []workflows.OrderRule
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		if _, err := s.repo.Get(ctx, workflowID); err != nil {
			return err
		}
		var err error
		out, err = s.rules.ListRules(ctx, workflowID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listOrderRules: %w", err)
	}
	return out, nil
}

// CreateRule adds a rule to a workflow.
func (s *Service) CreateRule(ctx context.Context, workflowID string, in workflows.RuleInput) (*workflows.OrderRule, error) {
	r, err := workflows.NewOrderRule(tenant.IDFromContext(ctx), workflowID, in, s.now())
	if err != nil {
		return nil, fmt.Errorf("createOrderRule: %w", err)
	}
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		if _, err := s.repo.Get(ctx, workflowID); err != nil {
			return err
		}
		if err := s.ruleNameFree(ctx, r.Name, ""); err != nil {
			return err
		}
		if err := s.rules.CreateRule(ctx, r); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.OrderRuleCreated, r.ID, eventrecord.Data{
			"workflow_id": r.WorkflowID, "name": r.Name, "enabled": r.Enabled, "sources": r.Sources,
			"payment_method_count": len(r.PaymentMethods), "payment_methods": strings.Join(r.PaymentMethods, ","),
			"payment_kinds": strings.Join(r.PaymentKinds, ","), "payment_accounts": strings.Join(r.PaymentAccounts, ","),
			"paid_at_checkout": r.PaidAtCheckout, "trigger_status": r.TriggerStatus,
			"action": r.Action, "send_email": r.SendEmail, "settle": r.Settle, "hold_zero_vat": r.HoldZeroVAT,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("createOrderRule: %w", err)
	}
	return r, nil
}

// UpdateRule changes a rule; turning it on starts it today.
func (s *Service) UpdateRule(ctx context.Context, id string, in workflows.RuleInput) (*workflows.OrderRule, error) {
	var out *workflows.OrderRule
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		r, err := s.rules.GetRule(ctx, id)
		if err != nil {
			return err
		}
		before := *r
		if err := r.Revise(in, s.now()); err != nil {
			return err
		}
		if err := s.ruleNameFree(ctx, r.Name, r.ID); err != nil {
			return err
		}
		if err := s.rules.UpdateRule(ctx, r); err != nil {
			return err
		}
		out = r
		return eventrecord.Record(ctx, s.outbox, events.OrderRuleUpdated, r.ID, eventrecord.NewChanges().
			Set("name", before.Name, r.Name).
			Set("enabled", before.Enabled, r.Enabled).
			Set("sources", joinSources(before), joinSources(*r)).
			Set("payment_method_count", len(before.PaymentMethods), len(r.PaymentMethods)).
			Set("payment_methods", strings.Join(before.PaymentMethods, ","), strings.Join(r.PaymentMethods, ",")).
			Set("payment_kinds", strings.Join(before.PaymentKinds, ","), strings.Join(r.PaymentKinds, ",")).
			Set("payment_accounts", strings.Join(before.PaymentAccounts, ","), strings.Join(r.PaymentAccounts, ",")).
			Set("paid_at_checkout", before.PaidAtCheckout, r.PaidAtCheckout).
			Set("trigger_status", before.TriggerStatus, r.TriggerStatus).
			Set("action", before.Action, r.Action).
			Set("send_email", before.SendEmail, r.SendEmail).
			Set("settle", before.Settle, r.Settle).
			Set("hold_zero_vat", before.HoldZeroVAT, r.HoldZeroVAT).
			Set("active_from", dayText(before), dayText(*r)))
	})
	if err != nil {
		return nil, fmt.Errorf("updateOrderRule: %w", err)
	}
	return out, nil
}

// DeleteRule removes a rule; invoices it made stay.
func (s *Service) DeleteRule(ctx context.Context, id string) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		r, err := s.rules.GetRule(ctx, id)
		if err != nil {
			return err
		}
		if err := s.rules.DeleteRule(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.OrderRuleDeleted, id, eventrecord.Data{"name": r.Name})
	})
	if err != nil {
		return fmt.Errorf("deleteOrderRule: %w", err)
	}
	return nil
}

func (s *Service) ruleNameFree(ctx context.Context, name, self string) error {
	all, err := s.rules.ListRules(ctx, "")
	if err != nil {
		return err
	}
	for _, r := range all {
		if r.ID != self && strings.EqualFold(r.Name, name) {
			return workflows.ErrRuleNameTaken
		}
	}
	return nil
}

func joinSources(r workflows.OrderRule) string {
	out := make([]string, len(r.Sources))
	for i, s := range r.Sources {
		out[i] = string(s)
	}
	return strings.Join(out, ",")
}

func dayText(r workflows.OrderRule) string {
	if r.ActiveFrom == nil {
		return ""
	}
	return r.ActiveFrom.Format("2006-01-02")
}
