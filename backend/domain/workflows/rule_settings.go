package workflows

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var ErrRuleWalkInNameInvalid = errs.New("ORDER_RULE_WALK_IN_NAME_INVALID", "the name for a sale without a customer is one line of at most 100 characters")

const maxWalkInName = 100

// RuleSettings are the shop's settings for every order rule.
type RuleSettings struct {
	// WalkInName is who the invoice a rule makes is addressed to when its
	// order has no customer and no billing name -- a sale at the till. ""
	// is the standard name in the invoice's language.
	WalkInName string
}

// NewRuleSettings checks and tidies the settings: a one line name.
func NewRuleSettings(walkInName string) (RuleSettings, error) {
	name := strings.TrimSpace(walkInName)
	if utf8.RuneCountInString(name) > maxWalkInName || strings.ContainsAny(name, "\r\n") {
		return RuleSettings{}, ErrRuleWalkInNameInvalid
	}
	return RuleSettings{WalkInName: name}, nil
}

// RuleSettingsRepository stores the shop's RuleSettings, in the tenant's
// transaction.
type RuleSettingsRepository interface {
	// RuleSettings is the shop's; the zero settings when never saved.
	RuleSettings(ctx context.Context) (RuleSettings, error)
	// SaveRuleSettings replaces them.
	SaveRuleSettings(ctx context.Context, s RuleSettings) error
}
