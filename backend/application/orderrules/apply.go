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
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/invoices"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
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
	// invoicer makes, issues and settles the invoice
	// (application/invoices).
	invoicer interface {
		FindBySalesOrder(ctx context.Context, salesOrderID string) (*invoices.Invoice, error)
		FromOrderUnder(ctx context.Context, salesOrderID string, terms appinvoices.OrderTerms) (*invoices.Invoice, error)
		Issue(ctx context.Context, id string) (*invoices.Invoice, error)
		// IssuePaid issues an invoice about to be recorded paid in full,
		// so it keeps the paid payment text.
		IssuePaid(ctx context.Context, id string) (*invoices.Invoice, error)
		RecordPayment(ctx context.Context, invoiceID string, in appinvoices.PaymentInput) (*invoices.Invoice, error)
	}
	// mailer emails an issued invoice with its workflow's email
	// (application/documents).
	mailer interface {
		SendInvoiceByItself(ctx context.Context, id string) error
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
	Settings   workflows.RuleSettingsRepository
	Orders     orderReader
	Origins    originReader
	Activities oms.SalesOrderActivityRepository
	Invoices   invoicer
	Mailer     mailer
	Notifier   notifier
	Outbox     eventrecord.Enqueuer
	Now        func() time.Time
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
	case errors.Is(err, invoices.ErrOrderAlreadyInvoiced):
		return nil
	case err != nil && !coded(err):
		return fmt.Errorf("applyOrderRule: %w", err)
	case err != nil:
		a.failed(ctx, rule, order, "", stepCreate, err)
		return nil
	}
	// A 0% line from a channel is nearly always its missing tax setting,
	// not a zero-rated sale: once issued, only a credit note undoes it.
	if n := inv.ZeroRatedLines(); rule.Action == workflows.RuleIssue && n > 0 {
		a.held(ctx, rule, order, inv.ID, n)
		return nil
	}
	paid := false
	if rule.Action == workflows.RuleIssue {
		// A paid order's invoice says it was paid: it is, at the till or
		// online, even when recording the payment fails below.
		settles := rule.Settle && paidFor(order)
		issue := a.d.Invoices.Issue
		if settles {
			issue = a.d.Invoices.IssuePaid
		}
		issued, err := issue(ctx, inv.ID)
		if err != nil {
			a.failed(ctx, rule, order, inv.ID, stepIssue, err)
			return nil
		}
		if settles {
			if err := a.settle(ctx, order, issued); err != nil {
				a.failed(ctx, rule, order, inv.ID, stepPay, err)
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

// paidFor reports whether the order was paid, so its invoice is settled
// (a POS sale is paid at the till), and for an amount.
func paidFor(order *oms.SalesOrder) bool {
	return order.PaymentStatus() == oms.PaymentStatusPaid && order.TotalMinorUnits > 0
}

// settle records the order's payment on its issued invoice: its total, on
// the issue date, booked on the financial account of its payment method
// -- not waiting on suspense for a bank transaction, as card and
// provider sales are paid out in batches that never match one sale.
func (a *Applier) settle(ctx context.Context, order *oms.SalesOrder, inv *invoices.Invoice) error {
	if a.d.Settings == nil {
		return workflows.ErrRuleNoPaymentAccount
	}
	var booking *workflows.PaymentBooking
	err := tenant.WithTenant(ctx, a.d.DB, func(ctx context.Context) error {
		var err error
		booking, err = a.d.Settings.PaymentBookingFor(ctx, order.PaymentMethod)
		return err
	})
	if err != nil {
		return err
	}
	if booking.LedgerAccountID == nil {
		return workflows.ErrRulePaymentAccountNotBooked
	}
	paidOn := a.d.Now().UTC()
	if inv.IssueDate != nil {
		paidOn = *inv.IssueDate
	}
	_, err = a.d.Invoices.RecordPayment(ctx, inv.ID, appinvoices.PaymentInput{
		PaidOn: paidOn, AmountMinor: order.TotalMinorUnits, LedgerAccountID: booking.LedgerAccountID,
		// Recorded once: the order's payment the invoice has from another
		// source (an import) is linked instead (application/paydedupe).
		Source: &dedupe.Ref{Source: paydedupe.SourceOrder, ExternalID: order.ID}})
	return err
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
