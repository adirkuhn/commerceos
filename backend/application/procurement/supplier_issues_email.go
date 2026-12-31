package procurement

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	procurementDomain "github.com/adirkuhn/commerceos/domain/procurement"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// supplierEmails writes the supplier issues email from the shop's Message
// Center template, or a text typed by hand in the shop's frame (#409).
type supplierEmails interface {
	Template(ctx context.Context, key string, lang locale.Locale, values map[string]any) (*mcDomain.DocumentEmail, error)
	Written(ctx context.Context, subject, message string) (*mcDomain.DocumentEmail, error)
}

// SupplierIssuesEmail is what a purchase order's page offers to send the
// supplier: its address and the template's words for the chosen issues,
// in the shop's language.
type SupplierIssuesEmail struct {
	// To is the supplier's address; "" when it has none.
	To          string
	Subject     string
	Body        string
	TemplateKey string
}

// ComposeSupplierIssuesEmailUseCase writes the supplier issues email for
// some of a purchase order's issues; it sends and changes nothing.
type ComposeSupplierIssuesEmailUseCase struct {
	db     *gorm.DB
	deps   SupplierIssueDeps
	emails supplierEmails
}

func NewComposeSupplierIssuesEmailUseCase(db *gorm.DB, deps SupplierIssueDeps, emails supplierEmails) *ComposeSupplierIssuesEmailUseCase {
	return &ComposeSupplierIssuesEmailUseCase{db: db, deps: deps, emails: emails}
}

func (uc *ComposeSupplierIssuesEmailUseCase) Execute(ctx context.Context, purchaseOrderID string, refs []procurementDomain.SupplierIssueRef) (*SupplierIssuesEmail, error) {
	if len(refs) == 0 {
		return nil, fmt.Errorf("composeSupplierIssuesEmail: %w", procurementDomain.ErrNoSupplierIssuesSelected)
	}
	var claim *supplierClaim
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		claim, err = uc.deps.claimOf(ctx, purchaseOrderID, refs)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("composeSupplierIssuesEmail: %w", err)
	}
	email, err := uc.emails.Template(ctx, mcDomain.DefaultSupplierIssues, "", claim.values())
	if err != nil {
		return nil, fmt.Errorf("composeSupplierIssuesEmail: %w", err)
	}
	out := &SupplierIssuesEmail{Subject: email.Subject, Body: email.Text, TemplateKey: mcDomain.DefaultSupplierIssues}
	if claim.list.Supplier != nil {
		out.To = claim.list.Supplier.Email
	}
	return out, nil
}

// supplierClaim is a purchase order's issues chosen to claim.
type supplierClaim struct {
	po     *procurementDomain.PurchaseOrder
	list   *SupplierIssueList
	issues []SupplierIssueView
}

// claimOf is refs' issues of the purchase order; every ref must be one of
// its issues. Call inside tenant.WithTenant.
func (d SupplierIssueDeps) claimOf(ctx context.Context, purchaseOrderID string, refs []procurementDomain.SupplierIssueRef) (*supplierClaim, error) {
	po, err := d.PurchaseOrders.FindByID(ctx, purchaseOrderID)
	if err != nil {
		return nil, err
	}
	list, err := d.list(ctx, purchaseOrderID)
	if err != nil {
		return nil, err
	}
	claim := &supplierClaim{po: po, list: list}
	for _, ref := range refs {
		view, ok := findView(list.Issues, ref)
		if !ok {
			return nil, procurementDomain.ErrSupplierIssueNotFound
		}
		claim.issues = append(claim.issues, view)
	}
	return claim, nil
}

func findView(views []SupplierIssueView, ref procurementDomain.SupplierIssueRef) (SupplierIssueView, bool) {
	for _, v := range views {
		if v.Ref == ref {
			return v, true
		}
	}
	return SupplierIssueView{}, false
}

// values are the template's variables: the supplier, the order and the
// items by kind, each named the way the supplier knows it.
func (c *supplierClaim) values() map[string]any {
	v := map[string]any{
		"po_ref": procurementDomain.PurchaseOrderRef(c.po.ID), "order_date": documents.Date(&c.po.CreatedAt), "supplier_name": "",
	}
	if c.list.Supplier != nil {
		v["supplier_name"] = c.list.Supplier.Name
	}
	for _, kind := range []procurementDomain.SupplierIssueKind{
		procurementDomain.SupplierIssueMissing, procurementDomain.SupplierIssueDamaged, procurementDomain.SupplierIssueLost,
	} {
		var items []any
		for _, issue := range c.issues {
			if issue.Kind == kind {
				items = append(items, issueValues(issue))
			}
		}
		v["has_"+string(kind)], v[string(kind)+"_items"] = len(items) > 0, items
	}
	return v
}

func issueValues(issue SupplierIssueView) map[string]any {
	v := map[string]any{"quantity": issue.Quantity, "item": supplierItemName(issue), "supplier_code": issue.SupplierSKU, "reason": issue.Reason}
	if issue.Kind == procurementDomain.SupplierIssueMissing {
		v["ordered"], v["received"] = issue.ExpectedQty, issue.ReceivedQty
	}
	return v
}

// supplierItemName names the item the way the supplier knows it: their
// own line text first, then ours.
func supplierItemName(issue SupplierIssueView) string {
	for _, name := range []string{issue.SupplierDescription, deref(issue.ProductName), deref(issue.SKUCode), issue.SupplierSKU} {
		if strings.TrimSpace(name) != "" {
			return name
		}
	}
	return "—"
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// sameText reports whether a message is the offered one unchanged, line
// endings and outer spaces aside.
func sameText(offered *mcDomain.DocumentEmail, subject, body string) bool {
	norm := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	return norm(offered.Subject) == norm(subject) && norm(offered.Text) == norm(body)
}
