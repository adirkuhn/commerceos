// Package invoices holds the use cases of sales invoices: drafts made from
// scratch or from a sales order, edited, issued once, and deleted while
// still drafts.
package invoices

import (
	"context"
	"errors"
	"fmt"
	"github.com/adirkuhn/commerceos/domain/vatnumber"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/application/shopday"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/customfields"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/parties"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
	"github.com/adirkuhn/commerceos/domain/pms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type customerFinder interface {
	FindByID(ctx context.Context, id string) (*customersDomain.Customer, error)
}

// workflowLister reads the shop's workflows in the use case's transaction.
type workflowLister interface {
	List(ctx context.Context) ([]workflows.Workflow, error)
}

// emailTexter is the email an issued invoice offers in a workflow, paid or
// not, placeholders unfilled: the workflow's own text, else its Message
// Center template's (application/documents, #409).
type emailTexter interface {
	InvoiceEmailText(ctx context.Context, inv invoices.Invoice, w workflows.Workflow, paid bool) (invoices.EmailText, error)
}

// paymentTexter fills in an issued invoice's payment text, as printed:
// its workflow's paid text when paid (nothing left to pay). SaysPaid
// tells an invoice that keeps the paid text.
type paymentTexter interface {
	PaymentText(ctx context.Context, inv invoices.Invoice, paid bool) (string, error)
	SaysPaid(ctx context.Context, inv invoices.Invoice) (bool, error)
}

// orderSource reads a sales order and its lines.
type orderSource interface {
	FindByID(ctx context.Context, id string) (*oms.SalesOrder, error)
	// GetForUpdate is FindByID holding the order's row until the
	// transaction ends (see lockOrderAndInvoice).
	GetForUpdate(ctx context.Context, id string) (*oms.SalesOrder, error)
	// ListAllBySalesOrder: goods lines, then shipping and fees.
	ListAllBySalesOrder(ctx context.Context, salesOrderID string) ([]oms.SalesOrderLineItem, error)
}

// Service runs the invoice use cases, each in its own tenant transaction.
type Service struct {
	db        *gorm.DB
	repo      invoices.Repository
	customers customerFinder
	orders    orderSource
	links     orderLinks
	vat       vat.Repository
	shop      settingsDomain.Repository
	outbox    eventrecord.Enqueuer
	now       func() time.Time
	recurring invoices.RecurringRepository
	files     pms.FileStorage
	workflows workflowLister
	texts     paymentTexter
	emails    emailTexter
	reminders invoices.ReminderRepository
	sends     invoices.SendRepository
	// orderPayments records a paid order's payment on its invoice; nil
	// records none.
	orderPayments *OrderPayments
	oss           ossPolicy
	senders       senderChecker
	fields        requiredFields
	rates         rateFinder
	dedupe        *Dedupe
	// repair is nil when the order total repair is not set up.
	repair *OrderRepair
	// importFix is nil when imported invoices are not corrected
	// (WithImportCorrection).
	importFix *ImportCorrection
	// payRefs is nil when a source's payment is recorded without looking
	// for it (see WithPaymentRefs).
	payRefs paydedupe.Refs
	// reopen is nil when issued invoices are not reopened (WithReopen).
	reopen *Reopen
	// refunds is nil when an order's refunds are linked to nothing
	// (WithOrderRefunds).
	refunds oms.SalesOrderRefundLinks
	// credits is nil when a refund recorded after its invoice was issued
	// gets no credit note (WithRefundCredits).
	credits oms.SalesOrderRefundCredits
	// added is nil when items added to an order after its invoice was
	// issued are left alone (WithAddedLines).
	added invoices.AddedLineRepository
	// pastOrders lists past orders to invoice in bulk (#326).
	pastOrders invoices.PastOrderLister
}

// ossPolicy says, in the caller's transaction, the shop's own country and
// whether its sales to consumers elsewhere in the EU charge their
// country's VAT (application/vatreturn).
type ossPolicy interface {
	OSSFor(ctx context.Context) (home string, active bool, err error)
}

// WithOSS charges a consumer in another EU country that country's VAT
// once the shop is registered for OSS or past the threshold: a draft's
// home-rate lines take the OSS code of the same rate, and back again.
// Without it lines keep the code they were given.
func (s *Service) WithOSS(p ossPolicy) *Service {
	s.oss = p
	return s
}

func NewService(db *gorm.DB, repo invoices.Repository, customers customerFinder, orders orderSource, vatCodes vat.Repository, shop settingsDomain.Repository, outbox eventrecord.Enqueuer) *Service {
	return &Service{db: db, repo: repo, customers: customers, orders: orders, vat: vatCodes, shop: shop, outbox: outbox, now: time.Now}
}

// WithWorkflows reads the shop's workflows, for an invoice's payment term.
// Without them every invoice follows the standard workflow.
func (s *Service) WithWorkflows(w workflowLister) *Service {
	s.workflows = w
	return s
}

// WithEmailTexts tells which email a planned send still says, so moving
// an invoice to another workflow gives it the new workflow's (#409);
// without it the workflows' own texts are compared.
func (s *Service) WithEmailTexts(t emailTexter) *Service {
	s.emails = t
	return s
}

// WithPaymentTexts fills in an invoice's payment text when it is issued,
// to keep it as sent. Without it issued invoices keep none and show their
// workflow's current text.
func (s *Service) WithPaymentTexts(t paymentTexter) *Service {
	s.texts = t
	return s
}

// requiredFields checks, in the caller's transaction, that a record has
// the shop's required custom fields filled in (application/customfields).
type requiredFields interface {
	Check(ctx context.Context, entity customfields.Entity, entityID, lang string) error
}

// WithCustomFields refuses to issue an invoice by hand while a required
// custom field is empty. Invoices issued by the shop's automations
// (recurring invoices, order rules) are not held back.
func (s *Service) WithCustomFields(r requiredFields) *Service {
	s.fields = r
	return s
}

// WithClock sets what "today" is, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// LineInput is a line as typed.
type LineInput struct {
	// ID is the saved line of the draft this one is, when it is one: a
	// line copied from an order keeps the amounts it was charged while
	// its quantity, unit price and VAT code stay as they were
	// (invoices.KeepCopied). "" (or an id that is not the draft's) is a
	// line typed in.
	ID             string
	Description    string
	QuantityMilli  int64
	UnitPriceMinor int64
	VATCodeID      *string
	ProductID      *string
	SKUID          *string
	// LedgerAccountID is the line's category (a revenue account); nil
	// books it to the sales account.
	LedgerAccountID *string
	// charged is set on a line copied from an order line only (orderLine):
	// the amounts the order charged, kept as the line's.
	charged *charged
}

// charged is what an order line charged: its net and its VAT.
type charged struct{ net, vat int64 }

// WithCharged is the line as charged elsewhere, such as on an invoice
// imported from bookkeeping: its net and VAT are kept as the line's
// amounts (invoices.Line.SetCopied), as for a line copied from an order,
// and its unit price only shows them per unit.
func (l LineInput) WithCharged(net, vat int64) LineInput {
	l.charged = &charged{net: net, vat: vat}
	return l
}

// DraftInput is a draft as typed. Empty fields take the customer's
// defaults, then the shop's.
type DraftInput struct {
	CustomerID *string
	// BillTo, when sent, is used as is; otherwise it follows the customer.
	BillTo           *invoices.BillTo
	Reference        string
	Currency         string
	PricesIncludeTax bool
	Language         string
	IssueDate        *time.Time
	PaymentTermDays  *int
	// WorkflowID nil takes the customer's, then the shop's default.
	WorkflowID *string
	Notes      string
	// LayoutID nil prints in the default invoice layout.
	LayoutID *string
	Lines    []LineInput
}

func (s *Service) CreateDraft(ctx context.Context, in DraftInput) (*invoices.Invoice, error) {
	var out invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv := invoices.Invoice{TenantID: tenant.IDFromContext(ctx), Status: invoices.Draft, CreatedAt: s.now().UTC()}
		if err := s.fill(ctx, &inv, in); err != nil {
			return err
		}
		if err := s.repo.Create(ctx, &inv); err != nil {
			return err
		}
		out = inv
		return s.recordCreated(ctx, inv)
	})
	if err != nil {
		return nil, fmt.Errorf("createInvoice: %w", err)
	}
	return &out, nil
}

// Preview is a draft as typed, filled in as CreateDraft would, but not
// saved: what an invoice being made would print.
func (s *Service) Preview(ctx context.Context, in DraftInput) (*invoices.Invoice, error) {
	inv := invoices.Invoice{TenantID: tenant.IDFromContext(ctx), Status: invoices.Draft, CreatedAt: s.now().UTC()}
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error { return s.fill(ctx, &inv, in) })
	if err != nil {
		return nil, fmt.Errorf("previewInvoice: %w", err)
	}
	return &inv, nil
}

func (s *Service) UpdateDraft(ctx context.Context, id string, in DraftInput) (*invoices.Invoice, error) {
	var out invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if inv.Status != invoices.Draft {
			return invoices.ErrNotDraft
		}
		before := *inv
		before.Lines = append([]invoices.Line(nil), inv.Lines...)
		if err := s.fill(ctx, inv, in); err != nil {
			return err
		}
		keepCopied(before.Lines, in.Lines, inv)
		if (inv.SalesOrderID != nil || inv.IsCreditNote()) && invoices.LinesChanged(before.Lines, inv.Lines) {
			// Typed by hand now: the order's refunds no longer remake
			// them, and the shop has seen any refund it was told of.
			inv.LinesEdited, inv.RefundReview = true, false
		}
		if before.NumberKept() && in.WorkflowID == nil {
			// None picked keeps the workflow its number is of.
			inv.WorkflowID = before.WorkflowID
		}
		if err := invoices.KeepNumbered(before, inv); err != nil {
			return err
		}
		if inv.IsCreditNote() {
			// A credit note is addressed as the invoice it credits.
			inv.CustomerID, inv.BillTo, inv.Currency = before.CustomerID, before.BillTo, before.Currency
		}
		if err := s.repo.Update(ctx, inv); err != nil {
			return err
		}
		out = *inv
		return eventrecord.Record(ctx, s.outbox, events.InvoiceUpdated, inv.ID, eventrecord.NewChanges().
			Set("customer_id", before.CustomerID, inv.CustomerID).
			Set("reference", before.Reference, inv.Reference).
			Set("currency", before.Currency, inv.Currency).
			Set("prices_include_tax", before.PricesIncludeTax, inv.PricesIncludeTax).
			Set("language", before.Language, inv.Language).
			Set("layout_id", before.LayoutID, inv.LayoutID).
			Set("payment_term_days", before.PaymentTermDays, inv.PaymentTermDays).
			Set("workflow_id", before.WorkflowID, inv.WorkflowID).
			Set("line_count", len(before.Lines), len(inv.Lines)))
	})
	if err != nil {
		return nil, fmt.Errorf("updateInvoice: %w", err)
	}
	return &out, nil
}

// shopNow is now on the shop's clock, so a date taken from it (an issue
// date, "today" for a schedule) is the shop's day, not UTC's.
func (s *Service) shopNow(ctx context.Context) (time.Time, error) {
	return shopday.Now(ctx, s.shop, s.now())
}

// Issue numbers, dates and fixes a complete draft. The number is taken
// only once the draft is known to be complete, so the series has no gaps.
func (s *Service) Issue(ctx context.Context, id string) (*invoices.Invoice, error) {
	out, _, err := s.issueDraft(ctx, id, false)
	return out, err
}

// issueDraft issues a draft; settle also records the payment of the paid
// order it was made from, in the same transaction, when that payment can
// be recorded (OrderPaymentReady): only then does it keep the paid payment
// text. Otherwise it is issued as any other and plan says why. A payment
// that fails to save fails the issue, so no invoice says it was paid
// without its payment.
func (s *Service) issueDraft(ctx context.Context, id string, settle bool) (*invoices.Invoice, OrderPayment, error) {
	var out invoices.Invoice
	plan := OrderPayment{State: OrderPaymentNone}
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if settle {
			// Settling records the order's payment: the order's row is
			// locked before the invoice's, as every change of both does.
			if inv, err = s.lockForOrderPayment(ctx, *inv); err != nil {
				return err
			}
		}
		today, err := s.shopNow(ctx)
		if err != nil {
			return err
		}
		probe := *inv
		if err := probe.Issue("probe", today); err != nil {
			return err
		}
		if s.fields != nil {
			if err := s.fields.Check(ctx, customfields.Invoice, inv.ID, inv.Language); err != nil {
				return err
			}
		}
		series := inv.WorkflowID
		if inv.IsCreditNote() {
			original, err := s.repo.Get(ctx, *inv.CreditsInvoiceID)
			if err != nil {
				return err
			}
			if err := invoices.CheckCredit(*original, *inv); err != nil {
				return err
			}
			series = original.WorkflowID
		}
		if settle {
			// Worked out as issued: its issue date keeps the payment out
			// of a closed period.
			if plan, err = s.orderPayment(ctx, probe); err != nil {
				return err
			}
		}
		paid := plan.State == OrderPaymentReady
		if err := s.issue(ctx, inv, series, today, paid); err != nil {
			return err
		}
		if err := s.repo.Update(ctx, inv); err != nil {
			return err
		}
		out = *inv
		if err := eventrecord.Record(ctx, s.outbox, events.InvoiceIssued, inv.ID,
			eventrecord.Data{"number": inv.Number, "gross_minor_units": inv.Totals().Gross, "currency": inv.Currency}); err != nil {
			return err
		}
		if paid {
			if _, err := s.recordPayment(ctx, inv.ID, plan.input(*inv.SalesOrderID)); err != nil {
				return err
			}
		}
		// The order's refunds paid back before it was issued (#295).
		if err := s.recordRefundPayments(ctx, inv.ID, ""); err != nil {
			return err
		}
		if !paid && s.refunds == nil {
			return nil
		}
		withPayments, err := s.repo.Get(ctx, inv.ID)
		if err != nil {
			return err
		}
		out = *withPayments
		return nil
	})
	if err != nil {
		return nil, plan, fmt.Errorf("issueInvoice: %w", err)
	}
	return &out, plan, nil
}

// issue numbers a complete draft in the series of the workflow series
// names (nil: the default's), and keeps its payment text as issued: the
// paid one when it is (about to be, paid) paid in full.
func (s *Service) issue(ctx context.Context, inv *invoices.Invoice, series *string, today time.Time, paid bool) error {
	probe := *inv
	if err := probe.Issue("probe", today); err != nil {
		return err
	}
	if err := s.fixRate(ctx, inv, *probe.IssueDate); err != nil {
		return err
	}
	w, err := s.workflow(ctx, series)
	if err != nil {
		return err
	}
	// A reopened draft is issued again under the number it keeps: none
	// is taken, and the counter stays where it is.
	number := inv.Number
	if !inv.NumberKept() {
		year := probe.IssueDate.Year()
		n, err := s.repo.NextNumber(ctx, string(w.NumberFormat), w.NumberFormat.SeriesYear(year))
		if err != nil {
			return err
		}
		number = w.NumberFormat.Number(year, n)
	}
	// The sender is fixed first: the payment text names its bank account.
	inv.FixSender(w.SenderIdentityID)
	if err := inv.Issue(number, today); err != nil {
		return err
	}
	if s.texts != nil && !inv.IsCreditNote() {
		paid = paid || inv.Settlement(today).Balance <= 0
		text, err := s.texts.PaymentText(ctx, *inv, paid)
		if err != nil {
			return err
		}
		if err := inv.FixPaymentText(text); err != nil {
			return err
		}
	}
	inv.UpdatedAt = today
	return nil
}

// SetLayout picks the layout an invoice prints in, also once issued: it
// changes only its look. nil is the shop's default.
func (s *Service) SetLayout(ctx context.Context, id string, layoutID *string) (*invoices.Invoice, error) {
	var out invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if inv.External {
			return invoices.ErrExternalNotHere
		}
		before := inv.LayoutID
		inv.LayoutID = layoutID
		inv.UpdatedAt = s.now().UTC()
		if err := s.repo.Update(ctx, inv); err != nil {
			return err
		}
		out = *inv
		return eventrecord.Record(ctx, s.outbox, events.InvoiceLayoutChanged, inv.ID, eventrecord.NewChanges().Set("layout_id", before, layoutID))
	})
	if err != nil {
		return nil, fmt.Errorf("setInvoiceLayout: %w", err)
	}
	return &out, nil
}

// SetWorkflow moves an issued invoice (or credit note) to another
// workflow; nil is the shop's default. Only what the workflow decides
// after issue follows it -- the email it is sent with, its reminders and
// the sender identity it goes out as (the new workflow's). Its number,
// dates, term, payment text and amounts stay as issued: an invoice
// issued before its payment text was kept keeps the one it showed
// (keepPaymentText). A draft changes its workflow in the editor, with
// its payment term.
func (s *Service) SetWorkflow(ctx context.Context, id string, workflowID *string) (*invoices.Invoice, error) {
	var out invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		switch {
		case inv.External:
			return invoices.ErrExternalNotHere
		case inv.Status != invoices.Issued:
			return invoices.ErrNotIssued
		}
		w, err := s.workflow(ctx, workflowID)
		if err != nil {
			return err
		}
		// Moved to where it already is: nothing changes, nothing to record.
		if sameID(inv.WorkflowID, workflowID) && sameID(inv.SenderIdentityID, w.SenderIdentityID) {
			out = *inv
			return nil
		}
		if err := s.retextPlanned(ctx, *inv, w); err != nil {
			return err
		}
		kept, err := s.keepPaymentText(ctx, inv)
		if err != nil {
			return err
		}
		before, beforeSender := inv.WorkflowID, inv.SenderIdentityID
		inv.WorkflowID, inv.SenderIdentityID = workflowID, w.SenderIdentityID
		inv.UpdatedAt = s.now().UTC()
		if err := s.repo.Update(ctx, inv); err != nil {
			return err
		}
		out = *inv
		return eventrecord.Record(ctx, s.outbox, events.InvoiceWorkflowChanged, inv.ID, eventrecord.NewChanges().
			Set("workflow_id", before, workflowID).Set("sender_identity_id", beforeSender, w.SenderIdentityID).
			Set("payment_text_kept", false, kept))
	})
	if err != nil {
		return nil, fmt.Errorf("setInvoiceWorkflow: %w", err)
	}
	return &out, nil
}

// keepPaymentText keeps, on an invoice issued before payment texts were
// kept with it, the text it shows now -- filled in from the workflow it
// is leaving, as asking to be paid, as its PDF does -- so moving it to
// another workflow leaves its PDF as issued. kept reports it did.
func (s *Service) keepPaymentText(ctx context.Context, inv *invoices.Invoice) (kept bool, err error) {
	if s.texts == nil || inv.IsCreditNote() || inv.PaymentText != "" {
		return false, nil
	}
	text, err := s.texts.PaymentText(ctx, *inv, false)
	if err != nil {
		return false, err
	}
	if err := inv.FixPaymentText(text); err != nil {
		return false, err
	}
	return inv.PaymentText != "", nil
}

// retextPlanned gives inv's planned emails that still say what its
// workflow says (unpaid or paid) the words of w, the workflow it moves to.
// An email the shop wrote itself goes as written. When the old workflow is
// gone there is nothing to recognise.
func (s *Service) retextPlanned(ctx context.Context, inv invoices.Invoice, w workflows.Workflow) error {
	if s.sends == nil {
		return nil
	}
	old, err := s.workflow(ctx, inv.WorkflowID)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	text := func(w workflows.Workflow, paid bool) (invoices.EmailText, error) {
		if s.emails != nil {
			t, err := s.emails.InvoiceEmailText(ctx, inv, w, paid)
			return invoices.EmailText{Subject: strings.TrimSpace(t.Subject), Body: strings.TrimSpace(t.Body)}, err
		}
		subject, body := w.EmailFor(inv.Language, paid)
		return invoices.EmailText{Subject: strings.TrimSpace(subject), Body: strings.TrimSpace(body)}, nil
	}
	for _, paid := range []bool{false, true} {
		from, err := text(old, paid)
		if err != nil {
			return err
		}
		to, err := text(w, paid)
		if err != nil {
			return err
		}
		if from == to {
			continue
		}
		if err := s.sends.RetextWaiting(ctx, inv.ID, from, to); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) DeleteDraft(ctx context.Context, id string) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if inv.Status != invoices.Draft {
			return invoices.ErrNotDraft
		}
		if inv.NumberKept() {
			return invoices.ErrNumberKept
		}
		// A draft credit note made for refunds lets go of them (#295).
		if err := s.unlinkCreditNote(ctx, *inv); err != nil {
			return err
		}
		if err := s.repo.Delete(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.InvoiceDeleted, id)
	})
	if err != nil {
		return fmt.Errorf("deleteInvoice: %w", err)
	}
	return nil
}

func (s *Service) Get(ctx context.Context, id string) (*invoices.Invoice, error) {
	var out *invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.repo.Get(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getInvoice: %w", err)
	}
	return out, nil
}

// List lists a page of the shop's invoices, newest first, with the number
// of every match; a payment state other than StateNone keeps the issued
// invoices (not credit notes) in that state today.
func (s *Service) List(ctx context.Context, f invoices.Filter, state invoices.PaymentState) ([]invoices.Invoice, int, error) {
	var out []invoices.Invoice
	var total int
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		if state == invoices.StateNone {
			var err error
			if out, err = s.repo.List(ctx, f); err != nil {
				return err
			}
			total, err = s.repo.Count(ctx, f)
			return err
		}
		today, err := shopday.Today(ctx, s.shop, s.now())
		if err != nil {
			return err
		}
		// The store works the state out and pages (#300): only the
		// page's invoices are read in full.
		f.Status, f.WithoutCreditNotes, f.Unlimited = invoices.Issued, true, false
		ids, n, err := s.repo.StatePage(ctx, f, state, today)
		if err != nil {
			return err
		}
		if out, err = s.repo.ListByIDs(ctx, ids); err != nil {
			return err
		}
		total = n
		return nil
	})
	if err != nil {
		return nil, 0, fmt.Errorf("listInvoices: %w", err)
	}
	return out, total, nil
}

// FindBySalesOrder returns the order's invoice, or ErrNotFound.
func (s *Service) FindBySalesOrder(ctx context.Context, salesOrderID string) (*invoices.Invoice, error) {
	var out *invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.invoiceOfOrder(ctx, salesOrderID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("findOrderInvoice: %w", err)
	}
	return out, nil
}

// fill applies a draft input over inv: customer defaults, then the shop's,
// then moves the lines to the VAT of the country sold to.
func (s *Service) fill(ctx context.Context, inv *invoices.Invoice, in DraftInput) error {
	if err := s.fillFields(ctx, inv, in); err != nil {
		return err
	}
	return s.destination(ctx, inv)
}

// fillFields is fill without the destination VAT: an invoice recorded
// from elsewhere keeps the VAT it was sent with.
func (s *Service) fillFields(ctx context.Context, inv *invoices.Invoice, in DraftInput) error {
	shop, err := s.shop.Get(ctx)
	if err != nil {
		return err
	}
	var customer *customersDomain.Customer
	if in.CustomerID != nil {
		if customer, err = s.customers.FindByID(ctx, *in.CustomerID); err != nil {
			return err
		}
	}
	inv.CustomerID = in.CustomerID
	switch {
	case in.BillTo != nil:
		inv.BillTo = trimBillTo(*in.BillTo)
	case customer != nil:
		inv.BillTo = billToOf(*customer)
	}
	inv.Reference = strings.TrimSpace(in.Reference)
	inv.Notes = strings.TrimSpace(in.Notes)
	inv.LayoutID = in.LayoutID
	inv.PricesIncludeTax = in.PricesIncludeTax
	inv.IssueDate = in.IssueDate
	inv.Currency = firstOf(strings.ToUpper(strings.TrimSpace(in.Currency)), shop.DefaultCurrency, "EUR")
	inv.Language = in.Language
	if inv.Language == "" && customer != nil {
		inv.Language = customer.Invoicing.Language
	}
	if inv.Language == "" {
		inv.Language = shopLanguage(string(shop.Language))
	}
	inv.WorkflowID = in.WorkflowID
	if inv.WorkflowID == nil && customer != nil {
		inv.WorkflowID = customer.Invoicing.WorkflowID
	}
	workflow, err := s.workflow(ctx, inv.WorkflowID)
	if err != nil {
		return err
	}
	switch {
	case in.PaymentTermDays != nil:
		inv.PaymentTermDays = *in.PaymentTermDays
	case customer != nil && customer.Invoicing.PaymentTermDays != nil:
		inv.PaymentTermDays = *customer.Invoicing.PaymentTermDays
	default:
		inv.PaymentTermDays = workflow.PaymentTermDays
	}
	if inv.Lines, err = s.lines(ctx, in.Lines, inv.PricesIncludeTax); err != nil {
		return err
	}
	inv.UpdatedAt = s.now().UTC()
	return inv.ValidateDraft()
}

// keepCopied gives each line of inv that is a saved line of the draft
// (in's ID) its id again, and the amounts it was copied with while it is
// unchanged (invoices.KeepCopied); their unit price follows how inv shows
// its prices.
func keepCopied(saved []invoices.Line, in []LineInput, inv *invoices.Invoice) {
	byID := make(map[string]invoices.Line, len(saved))
	for _, l := range saved {
		if l.ID != "" {
			byID[l.ID] = l
		}
	}
	for i := range inv.Lines {
		prev, ok := byID[in[i].ID]
		if !ok {
			continue
		}
		delete(byID, in[i].ID) // a line is the one it was once
		next := invoices.KeepCopied(prev, inv.Lines[i])
		next.ID = prev.ID
		if next.Copied() {
			next.SetCopied(*next.NetMinor, *next.VATMinor, inv.PricesIncludeTax)
		}
		inv.Lines[i] = next
	}
}

// workflow is the workflow an invoice following id goes by: that one (it
// must be the shop's), else the shop's default.
func (s *Service) workflow(ctx context.Context, id *string) (workflows.Workflow, error) {
	tenantID := tenant.IDFromContext(ctx)
	if s.workflows == nil {
		return workflows.Standard(tenantID), nil
	}
	all, err := s.workflows.List(ctx)
	if err != nil {
		return workflows.Workflow{}, err
	}
	w := workflows.For(all, tenantID, id)
	if id != nil && w.ID != *id {
		return workflows.Workflow{}, workflows.ErrNotFound
	}
	return w, nil
}

// lines resolves each line's VAT code to one of the shop's sales codes and
// keeps its rate. A line copied from an order keeps the order line's code
// whatever it is now (the order charged it) and the amounts it was
// charged, shown with prices including VAT or not as pricesIncludeTax.
func (s *Service) lines(ctx context.Context, in []LineInput, pricesIncludeTax bool) ([]invoices.Line, error) {
	if len(in) == 0 {
		return []invoices.Line{}, nil
	}
	all, err := s.vat.List(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]vat.Code, len(all))
	for _, c := range all {
		byID[c.ID] = c
	}
	out := make([]invoices.Line, len(in))
	for i, l := range in {
		line := invoices.Line{
			Description: strings.TrimSpace(l.Description), QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor,
			ProductID: l.ProductID, SKUID: l.SKUID, LedgerAccountID: l.LedgerAccountID,
		}
		if l.VATCodeID != nil {
			code, ok := byID[*l.VATCodeID]
			if !ok || (l.charged == nil && !(code.Kind == vat.Sales && code.Active)) {
				return nil, invoices.ErrUnknownVATCode
			}
			id := code.ID
			line.VATCodeID, line.VATRateBasisPoints = &id, code.RateBasisPoints
		}
		if l.charged != nil {
			line.SetCopied(l.charged.net, l.charged.vat, pricesIncludeTax)
		}
		out[i] = line
	}
	return out, nil
}

// destination moves a draft's lines to the VAT of the country it is sold
// to (see WithOSS).
func (s *Service) destination(ctx context.Context, inv *invoices.Invoice) error {
	if s.oss == nil || len(inv.Lines) == 0 {
		return nil
	}
	home, active, err := s.oss.OSSFor(ctx)
	if err != nil {
		return err
	}
	consumer := strings.TrimSpace(inv.BillTo.VATNumber) == ""
	all, err := s.vat.List(ctx)
	if err != nil {
		return err
	}
	byID := map[string]vat.Code{}
	for _, c := range all {
		byID[c.ID] = c
	}
	for i, l := range inv.Lines {
		if l.VATCodeID == nil || l.Copied() {
			// A copied line keeps the code its order charged.
			continue
		}
		if c, ok := vat.ForDestination(all, byID[*l.VATCodeID], inv.BillTo.Country, home, active && consumer); ok {
			id := c.ID
			inv.Lines[i].VATCodeID, inv.Lines[i].VATRateBasisPoints = &id, c.RateBasisPoints
		}
	}
	return nil
}

// FromOrder makes a draft from a sales order: its customer, addressed as
// the order's billing details say (billToOfCustomersOrder), and a copy of
// each order line as charged, shipping and fees included (orderLine). It
// comes to the order's total, cent for cent. An order is invoiced once.
func (s *Service) FromOrder(ctx context.Context, salesOrderID string) (*invoices.Invoice, error) {
	return s.FromOrderUnder(ctx, salesOrderID, OrderTerms{})
}

// OrderTerms are how an order rule invoices an order.
type OrderTerms struct {
	// WorkflowID is the rule's workflow; nil is the customer's, then the
	// shop's default.
	WorkflowID *string
	// WalkIn addresses an order with no customer and no billing name (a
	// sale at the till) to WalkInName -- "" is the standard name in the
	// invoice's language -- so it can be issued. Made by hand, such an
	// invoice is left for the shop to address.
	WalkIn     bool
	WalkInName string
}

// FromOrderUnder is FromOrder on an order rule's terms.
func (s *Service) FromOrderUnder(ctx context.Context, salesOrderID string, terms OrderTerms) (*invoices.Invoice, error) {
	var out invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.draftFromOrder(ctx, salesOrderID, terms)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("invoiceOrder: %w", err)
	}
	return &out, nil
}

// draftFromOrder is FromOrderUnder in the caller's tenant transaction.
func (s *Service) draftFromOrder(ctx context.Context, salesOrderID string, terms OrderTerms) (invoices.Invoice, error) {
	inv, err := s.buildFromOrder(ctx, salesOrderID, terms)
	if err != nil {
		return invoices.Invoice{}, err
	}
	return inv, s.saveOrderDraft(ctx, &inv)
}

// saveOrderDraft stores a draft buildFromOrder made.
func (s *Service) saveOrderDraft(ctx context.Context, inv *invoices.Invoice) error {
	if err := s.repo.Create(ctx, inv); err != nil {
		return err
	}
	if err := s.recordCreated(ctx, *inv); err != nil {
		return err
	}
	// Made net of the order's refunds: they are recorded on it.
	return s.linkOrderRefunds(ctx, *inv.SalesOrderID, inv.ID)
}

// buildFromOrder is the order's draft, not stored yet; an order with an
// invoice already has none (ErrOrderAlreadyInvoiced).
func (s *Service) buildFromOrder(ctx context.Context, salesOrderID string, terms OrderTerms) (invoices.Invoice, error) {
	var out invoices.Invoice
	err := func() error {
		if _, err := s.invoiceOfOrder(ctx, salesOrderID); err == nil {
			return invoices.ErrOrderAlreadyInvoiced
		} else if !errors.Is(err, invoices.ErrNotFound) {
			return err
		}
		order, err := s.orders.FindByID(ctx, salesOrderID)
		if err != nil {
			return err
		}
		items, err := s.orders.ListAllBySalesOrder(ctx, salesOrderID)
		if err != nil {
			return err
		}
		if oms.EveryGoodsLineRefunded(items) {
			return invoices.ErrOrderFullyRefunded
		}
		in := DraftInput{CustomerID: order.CustomerID, Reference: order.Number, Currency: order.CurrencyCode, WorkflowID: terms.WorkflowID}
		walkIn := false
		if order.CustomerID == nil {
			in.BillTo = billToOfOrder(*order)
			walkIn = terms.WalkIn && in.BillTo.Name == ""
		} else {
			customer, err := s.customers.FindByID(ctx, *order.CustomerID)
			if err != nil {
				return err
			}
			in.BillTo = billToOfCustomersOrder(*order, *customer)
		}
		in.PricesIncludeTax = pricesIncludeTax(items)
		var labelled []labelledLine
		in.Lines, labelled = orderLines(items)
		// It goes out as the order did when the order picked its own sender.
		inv := invoices.Invoice{TenantID: tenant.IDFromContext(ctx), Status: invoices.Draft, SalesOrderID: &order.ID,
			SenderIdentityID: order.SenderIdentityID, CreatedAt: s.now().UTC()}
		if err := s.fill(ctx, &inv, in); err != nil {
			return err
		}
		labelLines(&inv, labelled)
		if walkIn {
			inv.BillTo.Name = firstOf(strings.TrimSpace(terms.WalkInName), walkInLabel.in(inv.Language))
		}
		out = inv
		return nil
	}()
	return out, err
}

// extraLabel words an order's shipping or fee line in the invoice's
// language; the draft can be reworded before it is issued.
type extraLabel struct{ en, nl, pt string }

func (l extraLabel) in(language string) string {
	switch language {
	case "nl":
		return l.nl
	case "pt-BR":
		return l.pt
	}
	return l.en
}

// walkInLabel names who a sale without a customer is billed to when the
// shop has not named it (OrderTerms.WalkIn).
var walkInLabel = extraLabel{"Private customer", "Particulier", "Consumidor final"}

// chargeLabels word a shipping or fee line that has no name of its own.
var chargeLabels = map[oms.LineKind]extraLabel{
	oms.LineKindShipping: {"Shipping", "Verzending", "Frete"},
	oms.LineKindFee:      {"Fee", "Toeslag", "Taxa"},
}

type labelledLine struct {
	index int
	label extraLabel
}

// orderLines are the order's lines as invoiced -- net of what was
// refunded before (oms.InvoicedLines, #295) -- copied as charged
// (orderLine), and the shipping and fee lines among them that have no
// name of their own, to be worded in the invoice's language (labelLines).
func orderLines(items []oms.SalesOrderLineItem) ([]LineInput, []labelledLine) {
	var lines []LineInput
	var labelled []labelledLine
	for _, li := range oms.InvoicedLines(items) {
		if label, ok := chargeLabels[li.Kind]; ok && strings.TrimSpace(li.Name) == "" {
			labelled = append(labelled, labelledLine{index: len(lines), label: label})
		}
		lines = append(lines, orderLine(li))
	}
	return lines, labelled
}

// labelLines words inv's unnamed shipping and fee lines in its language.
func labelLines(inv *invoices.Invoice, labelled []labelledLine) {
	for _, l := range labelled {
		inv.Lines[l.index].Description = l.label.in(inv.Language)
	}
}

// pricesIncludeTax says how an order's invoice shows its prices: with
// VAT when its goods were stored with VAT included (a till sale, a shop
// that prices with VAT), else without; an order of charges only follows
// those. It only decides what is shown: each line's amounts are copied as
// charged either way.
func pricesIncludeTax(items []oms.SalesOrderLineItem) bool {
	var goods []oms.SalesOrderLineItem
	for _, li := range items {
		if !li.IsCharge() {
			goods = append(goods, li)
		}
	}
	if len(goods) == 0 {
		goods = items
	}
	if len(goods) == 0 {
		return false
	}
	for _, li := range goods {
		if !li.TotalIncludesTax {
			return false
		}
	}
	return true
}

// orderLine is an order line as an invoice line, copied as charged: its
// name, the quantity ordered, its SKU, category and VAT code, and its net
// and VAT as the order stored them (whichever way its total holds the
// VAT). Its unit price only shows that amount per unit. A weighed line is
// one package: its weight is printed with its name.
func orderLine(li oms.SalesOrderLineItem) LineInput {
	l := LineInput{Description: li.Name, SKUID: li.SKUID, VATCodeID: li.VATCodeID, LedgerAccountID: li.LedgerAccountID,
		QuantityMilli: li.Quantity * 1000, charged: &charged{net: li.TotalExclTax(), vat: li.TotalTaxMinorUnits}}
	if li.WeightGrams != nil {
		l.Description = fmt.Sprintf("%s (%.3f kg)", li.Name, float64(*li.WeightGrams)/1000)
	}
	if li.Quantity == 0 {
		// A line of no quantity still bills what it charged, once.
		l.QuantityMilli = 1000
	}
	return l
}

// billToOf addresses an invoice to a customer as stored. Its VAT number
// goes only under its company name (Customer.NamedByCompany), never under
// a person's: a number the shop wants under a person's name it types on
// the invoice itself.
func billToOf(c customersDomain.Customer) invoices.BillTo {
	b := c.Billing
	email := firstOf(b.Email, c.Email)
	bill := invoices.BillTo{
		Name: c.DisplayName(), Attention: c.Invoicing.Attention, Address1: b.Address1, Address2: b.Address2,
		Postcode: b.Postcode, City: b.City, Country: b.Country, Email: email,
	}
	if c.NamedByCompany() {
		bill.VATNumber = c.VATNumber
	}
	return bill
}

func billToOfOrder(o oms.SalesOrder) *invoices.BillTo {
	b := o.Billing
	name := firstOf(strings.TrimSpace(b.Company), strings.TrimSpace(b.FirstName+" "+b.LastName))
	return &invoices.BillTo{
		Name: name, Address1: b.Address1, Address2: b.Address2, Postcode: b.Postcode, City: b.City,
		Country: b.Country, Email: b.Email, VATNumber: b.VATNumber,
	}
}

// billToOfCustomersOrder addresses an invoice made from a customer's order
// as the buyer filled in that order; the customer fills only what the
// order left empty. The name is the first of: the order's billing company,
// the company name of a company customer (a private one's may be an
// employer typed once on an order: its orders without a company go to the
// person), the order's billing name, the customer's display name. Under a company name the order's billing name goes in
// attention, unless the customer has an invoicing attention of its own.
// The address is the order's as a whole, else the customer's: never
// mixed. The email is the order's, else the customer's. The VAT number,
// like the email, is not part of the address: see orderVATNumber.
func billToOfCustomersOrder(o oms.SalesOrder, c customersDomain.Customer) *invoices.BillTo {
	t := strings.TrimSpace
	ob, cb := o.Billing, c.Billing
	person := t(t(ob.FirstName) + " " + t(ob.LastName))
	var customerCompany string
	if c.Type == customersDomain.TypeCompany {
		customerCompany = t(c.CompanyName)
	}
	company := firstOf(t(ob.Company), customerCompany)
	name := firstOf(company, person, c.DisplayName())
	attention := t(c.Invoicing.Attention)
	if attention == "" && company != "" {
		attention = person
	}
	bill := &invoices.BillTo{Name: name, Attention: attention, Email: firstOf(t(ob.Email), cb.Email, c.Email),
		VATNumber: orderVATNumber(ob, c, company)}
	// An address is never mixed: the order's as a whole when it has any
	// of its lines (a country alone is none), else the customer's.
	addr := customersDomain.Address{Address1: cb.Address1, Address2: cb.Address2, Postcode: cb.Postcode, City: cb.City, Country: cb.Country}
	if t(ob.Address1) != "" || t(ob.Address2) != "" || t(ob.Postcode) != "" || t(ob.City) != "" {
		addr = customersDomain.Address{Address1: ob.Address1, Address2: ob.Address2, Postcode: ob.Postcode, City: ob.City, Country: ob.Country}
	}
	bill.Address1, bill.Address2, bill.Postcode, bill.City, bill.Country = addr.Address1, addr.Address2, addr.Postcode, addr.City, addr.Country
	return bill
}

// orderVATNumber is the VAT number an invoice from a customer's order is
// billed under: the one the buyer gave on the order (a webshop checkout's
// VAT field); else the customer's, only when the invoice is named by the
// customer's own company (company, the invoice's company name, is the
// customer's: parties.SameCompany). An invoice named by a person, or by
// another company, gets none: a VAT number makes the invoice a business
// sale (no OSS), and the customer's is neither the person's nor that
// company's.
func orderVATNumber(ob oms.Address, c customersDomain.Customer, company string) string {
	if v := strings.TrimSpace(ob.VATNumber); v != "" {
		return v
	}
	if !parties.SameCompany(company, c.CompanyName) {
		return ""
	}
	return c.VATNumber
}

func trimBillTo(b invoices.BillTo) invoices.BillTo {
	t := strings.TrimSpace
	return invoices.BillTo{
		Name: t(b.Name), Attention: t(b.Attention), Address1: t(b.Address1), Address2: t(b.Address2), Postcode: t(b.Postcode),
		City: t(b.City), Country: strings.ToUpper(t(b.Country)), Email: t(b.Email), VATNumber: vatnumber.Normalize(b.VATNumber),
	}
}

func shopLanguage(l string) string {
	for _, x := range invoices.Languages {
		if x == l {
			return l
		}
	}
	return "en"
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func (s *Service) recordCreated(ctx context.Context, inv invoices.Invoice) error {
	return eventrecord.Record(ctx, s.outbox, events.InvoiceCreated, inv.ID, eventrecord.Data{
		"sales_order_id": deref(inv.SalesOrderID), "customer_id": deref(inv.CustomerID),
		"credits_invoice_id": deref(inv.CreditsInvoiceID), "line_count": len(inv.Lines),
	})
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
