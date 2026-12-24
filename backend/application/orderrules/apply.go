// Package orderrules turns sales orders into invoices by the shop's order
// -> invoice rules (domain/workflows OrderRule), as their status changes.
package orderrules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/invoices"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type (
	// orderReader reads the order a rule looks at (domain/oms).
	orderReader interface {
		FindByID(ctx context.Context, id string) (*oms.SalesOrder, error)
	}
	// originReader is where an order came from (application/integrations).
	originReader interface {
		Of(ctx context.Context, salesOrderID string) (*integrationsDomain.SalesOrderOrigin, error)
	}
	// methodReader is the shop's payment methods (domain/paymentmethods).
	methodReader interface {
		MethodFor(ctx context.Context, channel, code string) (*paymentmethods.Method, error)
	}
	// invoicer makes, issues and settles the invoice
	// (application/invoices).
	invoicer interface {
		FindBySalesOrder(ctx context.Context, salesOrderID string) (*invoices.Invoice, error)
		FromOrderUnder(ctx context.Context, salesOrderID string, terms appinvoices.OrderTerms) (*invoices.Invoice, error)
		Issue(ctx context.Context, id string) (*invoices.Invoice, error)
		// IssueSettled issues an invoice and records its paid order's
		// payment with it, keeping the paid payment text; when that
		// payment cannot be recorded it is issued as any other, asking to
		// be paid, and unsettled is why.
		IssueSettled(ctx context.Context, id string) (inv *invoices.Invoice, unsettled error, err error)
	}
	// mailer emails an issued invoice with its workflow's email
	// (application/documents).
	mailer interface {
		SendInvoiceByItself(ctx context.Context, id string) error
	}
	// vatCodes are the shop's VAT codes (domain/vat).
	vatCodes interface {
		List(ctx context.Context) ([]vat.Code, error)
	}
	// notifier tells the shop (application/notifications).
	notifier interface {
		Execute(ctx context.Context, in appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error)
	}
)

// Deps is what Applier works with.
type Deps struct {
	DB    *gorm.DB
	Rules workflows.RuleRepository
	// Settings are the shop's settings for every rule; nil is none set.
	Settings workflows.RuleSettingsRepository
	Orders   orderReader
	Origins  originReader
	// Methods tells a rule the kind and account of the order's payment
	// method; nil: rules pick by code only.
	Methods    methodReader
	Activities oms.SalesOrderActivityRepository
	Invoices   invoicer
	Mailer     mailer
	Notifier   notifier
	Outbox     eventrecord.Enqueuer
	// VATCodes tells which codes are zero-rated on purpose (export,
	// reverse charge, exempt), so lines at them do not hold an invoice;
	// nil: every 0% line does.
	VATCodes vatCodes
	Now      func() time.Time
}

// Applier invoices an order by the first rule it matches.
type Applier struct{ d Deps }

func NewApplier(d Deps) *Applier {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Applier{d: d}
}

// The steps a rule takes, named when one fails.
const (
	stepCreate = "create"
	stepIssue  = "issue"
	stepPay    = "payment"
	stepEmail  = "email"
)

// Apply invoices the order when one of the shop's rules matches it as it is
// now. An order already invoiced is left alone, so a repeated event or two
// matching rules never make a second invoice. An error is returned only
// when nothing was made yet and trying again may work; a rule that cannot
// finish tells the shop and the order's activity instead, and is not tried
// again. Its invoice is looked for first, whatever the rules: that links an
// order that came in after its sale was recorded from elsewhere (an import,
// a till) to that invoice as soon as the order is here.
func (a *Applier) Apply(ctx context.Context, salesOrderID string) error {
	if _, err := a.d.Invoices.FindBySalesOrder(ctx, salesOrderID); err == nil {
		return nil
	} else if !errors.Is(err, invoices.ErrNotFound) {
		return fmt.Errorf("applyOrderRule: %w", err)
	}
	rule, order, settings, ok, err := a.match(ctx, salesOrderID)
	if err != nil || !ok {
		return err
	}
	inv, err := a.d.Invoices.FromOrderUnder(ctx, salesOrderID, appinvoices.OrderTerms{
		WorkflowID: &rule.WorkflowID, WalkIn: true, WalkInName: settings.WalkInName})
	switch {
	case errors.Is(err, invoices.ErrOrderAlreadyInvoiced),
		// Every item refunded (#295): nothing was sold, nothing to invoice.
		errors.Is(err, invoices.ErrOrderFullyRefunded):
		return nil
	case err != nil && !coded(err):
		return fmt.Errorf("applyOrderRule: %w", err)
	case err != nil:
		a.failed(ctx, rule, order, "", stepCreate, err)
		return nil
	}
	// A 0% line from a channel is nearly always its missing tax setting,
	// not a zero-rated sale: once issued, only a credit note undoes it.
	if rule.Action == workflows.RuleIssue && rule.HoldZeroVAT {
		n, err := a.unexpectedZeroRated(ctx, inv)
		if err != nil {
			a.failed(ctx, rule, order, inv.ID, stepIssue, err)
			return nil
		}
		if n > 0 {
			a.held(ctx, rule, order, inv.ID, n)
			return nil
		}
	}
	// A rule saved before #205 can email without recording the payment:
	// on a paid order that emails "please pay". Kept as a draft instead.
	if rule.Action == workflows.RuleIssue && rule.SendEmail && !rule.Settle && paidFor(order) {
		a.heldUnsettled(ctx, rule, order, inv.ID)
		return nil
	}
	paid := false
	if rule.Action == workflows.RuleIssue {
		// A paid order's invoice says it was paid only with its payment
		// recorded (#121): one whose payment cannot be recorded asks to be
		// paid like any open invoice, and the shop is told why.
		if !rule.Settle || !paidFor(order) {
			if _, err := a.d.Invoices.Issue(ctx, inv.ID); err != nil {
				a.failed(ctx, rule, order, inv.ID, stepIssue, err)
				return nil
			}
		} else {
			_, unsettled, err := a.d.Invoices.IssueSettled(ctx, inv.ID)
			if err != nil {
				a.failed(ctx, rule, order, inv.ID, stepIssue, err)
				return nil
			}
			if unsettled != nil {
				a.failed(ctx, rule, order, inv.ID, stepPay, unsettled)
				return nil
			}
			paid = true
		}
	}
	emailed := false
	if rule.SendEmail {
		if err := a.d.Mailer.SendInvoiceByItself(ctx, inv.ID); err != nil {
			a.failed(ctx, rule, order, inv.ID, stepEmail, err)
			return nil
		}
		emailed = true
	}
	a.done(ctx, rule, order, inv.ID, paid, emailed)
	return nil
}

// unexpectedZeroRated counts the invoice's lines that were expected to
// carry VAT and carry none. The shop's codes are read only when a line is
// at 0% or has no code.
func (a *Applier) unexpectedZeroRated(ctx context.Context, inv *invoices.Invoice) (int, error) {
	if inv.ZeroRatedLines(nil) == 0 || a.d.VATCodes == nil {
		return inv.ZeroRatedLines(nil), nil
	}
	onPurpose := map[string]bool{}
	err := tenant.WithTenant(ctx, a.d.DB, func(ctx context.Context) error {
		codes, err := a.d.VATCodes.List(ctx)
		for _, c := range codes {
			if c.ZeroRatedOnPurpose() {
				onPurpose[c.ID] = true
			}
		}
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("applyOrderRule: VAT codes: %w", err)
	}
	return inv.ZeroRatedLines(onPurpose), nil
}

// paidFor reports whether the order was paid, so its invoice is settled
// (a POS sale is paid at the till), and for an amount.
func paidFor(order *oms.SalesOrder) bool {
	return order.PaymentStatus() == oms.PaymentStatusPaid && order.TotalMinorUnits > 0
}

// match finds the rule for the order, if any, with the shop's rule
// settings.
func (a *Applier) match(ctx context.Context, salesOrderID string) (workflows.OrderRule, *oms.SalesOrder, workflows.RuleSettings, bool, error) {
	var rule workflows.OrderRule
	var order *oms.SalesOrder
	var settings workflows.RuleSettings
	found := false
	err := tenant.WithTenant(ctx, a.d.DB, func(ctx context.Context) error {
		rules, err := a.d.Rules.EnabledRules(ctx)
		if err != nil || len(rules) == 0 {
			return err
		}
		order, err = a.d.Orders.FindByID(ctx, salesOrderID)
		if errors.Is(err, oms.ErrSalesOrderNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		facts := workflows.OrderFacts{Status: order.Status, PaymentMethod: order.PaymentMethod, CreatedAt: order.CreatedAt}
		if origin, err := a.d.Origins.Of(ctx, salesOrderID); err == nil {
			facts.Source = oms.SalesOrderSource(origin.Origin)
		} else if !errors.Is(err, integrationsDomain.ErrSalesOrderOriginNotFound) {
			return err
		}
		if a.d.Methods != nil && facts.Source != "" && strings.TrimSpace(order.PaymentMethod) != "" {
			m, err := a.d.Methods.MethodFor(ctx, string(facts.Source), order.PaymentMethod)
			if err != nil {
				return err
			}
			if m != nil {
				facts.PaymentKind = string(m.Kind)
				if m.AccountID != nil {
					facts.PaymentAccountID = *m.AccountID
				}
			}
		}
		rule, found = workflows.FirstMatch(rules, facts)
		if !found || a.d.Settings == nil {
			return nil
		}
		settings, err = a.d.Settings.RuleSettings(ctx)
		return err
	})
	if err != nil {
		return rule, nil, settings, false, fmt.Errorf("applyOrderRule: %w", err)
	}
	if !found {
		return rule, nil, settings, false, nil
	}
	return rule, order, settings, true, nil
}

// coded reports an error the shop can act on (a domain refusal), as
// against a failure worth trying again.
func coded(err error) bool {
	_, _, ok := errs.CodeOf(err)
	return ok
}

func (a *Applier) done(ctx context.Context, rule workflows.OrderRule, order *oms.SalesOrder, invoiceID string, paid, emailed bool) {
	a.record(ctx, order.ID, oms.ActivityTypeInvoiceByRule, "Invoice made by rule "+rule.Name,
		map[string]any{"rule_name": rule.Name, "invoice_id": invoiceID, "action": rule.Action, "paid": paid, "emailed": emailed},
		events.OrderRuleApplied, eventrecord.Data{"rule_id": rule.ID, "invoice_id": invoiceID, "action": string(rule.Action), "paid": paid, "emailed": emailed})
}

// failed tells the shop and the order's activity that the rule could not
// finish; what it made stays for the shop to finish by hand.
func (a *Applier) failed(ctx context.Context, rule workflows.OrderRule, order *oms.SalesOrder, invoiceID, step string, cause error) {
	code, message, ok := errs.CodeOf(cause)
	if !ok {
		code, message = "INTERNAL", lastPart(cause)
	}
	a.record(ctx, order.ID, oms.ActivityTypeInvoiceRuleFailed, "Rule "+rule.Name+" could not finish the invoice: "+message,
		map[string]any{"rule_name": rule.Name, "invoice_id": invoiceID, "step": step, "code": code, "error": message},
		events.OrderRuleFailed, eventrecord.Data{"rule_id": rule.ID, "invoice_id": invoiceID, "step": step, "code": code})
	if a.d.Notifier == nil {
		return
	}
	link := "/sales-orders/" + order.ID
	if invoiceID != "" {
		link = "/invoices/" + invoiceID
	}
	if _, err := a.d.Notifier.Execute(ctx, appnotifications.CreateNotificationInput{Type: notificationsDomain.TypeOrderRuleFailed,
		Params: map[string]any{"number": order.Number, "rule": rule.Name, "error": message}, Link: link}); err != nil {
		log.Printf("order %s: notify rule failure: %v", order.ID, err)
	}
}

// held tells the shop and the order's activity that the rule kept the
// invoice as a draft for lines at 0% VAT: not issued, settled or emailed.
// Issued by hand once its VAT is right, it goes the normal way; the rule
// does not run again.
func (a *Applier) held(ctx context.Context, rule workflows.OrderRule, order *oms.SalesOrder, invoiceID string, lines int) {
	a.record(ctx, order.ID, oms.ActivityTypeInvoiceRuleHeld,
		fmt.Sprintf("Rule %s kept the invoice as draft: %d line(s) at 0%% VAT", rule.Name, lines),
		map[string]any{"rule_name": rule.Name, "invoice_id": invoiceID, "lines": lines},
		events.OrderRuleHeld, eventrecord.Data{"rule_id": rule.ID, "invoice_id": invoiceID, "lines": lines})
	if a.d.Notifier == nil {
		return
	}
	if _, err := a.d.Notifier.Execute(ctx, appnotifications.CreateNotificationInput{Type: notificationsDomain.TypeOrderRuleHeld,
		Params: map[string]any{"number": order.Number, "rule": rule.Name, "lines": lines}, Link: "/invoices/" + invoiceID}); err != nil {
		log.Printf("order %s: notify rule held: %v", order.ID, err)
	}
}

// heldUnsettled tells the shop and the order's activity that a rule which
// emails without recording the payment kept a paid order's invoice as a
// draft: not issued or emailed, so the customer is never asked to pay
// again.
func (a *Applier) heldUnsettled(ctx context.Context, rule workflows.OrderRule, order *oms.SalesOrder, invoiceID string) {
	const reason = "email_needs_settle"
	a.record(ctx, order.ID, oms.ActivityTypeInvoiceRuleHeld,
		"Rule "+rule.Name+" kept the invoice as draft: it emails without recording the payment, and the order is paid",
		map[string]any{"rule_name": rule.Name, "invoice_id": invoiceID, "reason": reason},
		events.OrderRuleHeld, eventrecord.Data{"rule_id": rule.ID, "invoice_id": invoiceID, "reason": reason})
	if a.d.Notifier == nil {
		return
	}
	if _, err := a.d.Notifier.Execute(ctx, appnotifications.CreateNotificationInput{Type: notificationsDomain.TypeOrderRuleHeldUnsettled,
		Params: map[string]any{"number": order.Number, "rule": rule.Name}, Link: "/invoices/" + invoiceID}); err != nil {
		log.Printf("order %s: notify rule held: %v", order.ID, err)
	}
}

// record writes the order's activity and the event together; a failure is
// logged -- the invoice stands either way.
func (a *Applier) record(ctx context.Context, orderID, activityType, summary string, meta map[string]any, action events.ActionType, data eventrecord.Data) {
	metadata, _ := json.Marshal(meta)
	err := tenant.WithTenant(ctx, a.d.DB, func(ctx context.Context) error {
		if err := a.d.Activities.Create(ctx, &oms.SalesOrderActivity{
			ID: idgen.NewV4(), TenantID: tenant.IDFromContext(ctx), SalesOrderID: orderID, UserID: oms.SystemUserID,
			ActivityType: activityType, Summary: summary, Metadata: metadata, CreatedAt: a.d.Now().UTC(),
		}); err != nil {
			return err
		}
		return eventrecord.Record(ctx, a.d.Outbox, action, orderID, data)
	})
	if err != nil {
		log.Printf("order %s: record rule outcome: %v", orderID, err)
	}
}

func lastPart(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		return msg[i+2:]
	}
	return msg
}
