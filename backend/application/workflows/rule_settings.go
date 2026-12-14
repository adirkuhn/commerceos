package workflows

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WithRuleSettings keeps the shop's settings for every order rule.
func (s *Service) WithRuleSettings(r workflows.RuleSettingsRepository) *Service {
	s.ruleSettings = r
	return s
}

// RuleSettings are the shop's settings for every order rule.
func (s *Service) RuleSettings(ctx context.Context) (workflows.RuleSettings, error) {
	var out workflows.RuleSettings
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.ruleSettings.RuleSettings(ctx)
		return err
	})
	if err != nil {
		return out, fmt.Errorf("getOrderRuleSettings: %w", err)
	}
	return out, nil
}

// SaveRuleSettings replaces the shop's settings for every order rule: the
// name a sale without a customer is billed to, and the account each
// payment method is paid into.
func (s *Service) SaveRuleSettings(ctx context.Context, walkInName string, accounts []workflows.PaymentAccount) (workflows.RuleSettings, error) {
	next, err := workflows.NewRuleSettings(walkInName, accounts)
	if err != nil {
		return next, fmt.Errorf("saveOrderRuleSettings: %w", err)
	}
	err = tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		before, err := s.ruleSettings.RuleSettings(ctx)
		if err != nil {
			return err
		}
		if err := s.ruleSettings.SaveRuleSettings(ctx, next); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.OrderRuleSettingsUpdated, tenant.IDFromContext(ctx), eventrecord.NewChanges().
			Set("walk_in_name", before.WalkInName, next.WalkInName).
			Set("payment_account_count", len(before.PaymentAccounts), len(next.PaymentAccounts)))
	})
	if err != nil {
		return next, fmt.Errorf("saveOrderRuleSettings: %w", err)
	}
	return next, nil
}
