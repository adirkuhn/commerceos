// Package setup is the first-run checklist: the few things a new shop sets
// up before CommerceOS works for it. Every step is read from the shop's
// real state, never from a stored "done" flag; only hiding the checklist
// is kept.
package setup

import (
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/settings"
)

// ErrAdminOnly: the checklist sets the shop up, for owners and admins only.
var ErrAdminOnly = errs.New("SETUP_CHECKLIST_ADMIN_ONLY", "only owners and admins set the shop up")

// Step is one thing to set up, in the order the checklist shows them.
type Step string

const (
	StepCompany  Step = "company"
	StepTimezone Step = "timezone"
	StepModules  Step = "modules"
	StepEmail    Step = "email"
	StepLayout   Step = "layout"
	StepChart    Step = "chart"
	StepPeriods  Step = "periods"
	StepBank     Step = "bank"
	StepWorkflow Step = "workflow"
	// StepPaymentMethods: every payment method orders used in the last 30
	// days has a place for its money (domain/paymentmethods).
	StepPaymentMethods Step = "payment_methods"
)

// Status is where a step stands.
type Status string

const (
	Done Status = "done"
	Todo Status = "todo"
	// Attention: set up, but not working (an email connection that fails).
	Attention Status = "attention"
)

// EmailState is the shop's own email connection.
type EmailState string

const (
	EmailNone      EmailState = ""
	EmailConnected EmailState = "connected"
	EmailFailing   EmailState = "failing"
)

// Facts are what the checklist reads from the shop.
type Facts struct {
	Modules settings.ModuleSet
	// Profile is nil while the company profile was never saved.
	Profile  *settings.CompanyProfile
	Timezone string
	// ModulesChosen: the shop saved its modules at least once.
	ModulesChosen bool
	Email         EmailState
	// Layouts is how many document layouts the shop has; LayoutLogo that
	// one of them carries a logo.
	Layouts    int
	LayoutLogo bool
	// Chart: the chart of accounts is set up.
	Chart bool
	// BookkeepingConfirmed: the VAT filing frequency and the financial
	// year's start were saved (the bookkeeping settings exist).
	BookkeepingConfirmed bool
	// BankAccounts counts the bank accounts; BankFed is true once one of
	// them has a statement import or a live bank connection.
	BankAccounts int
	BankFed      bool
	// WorkflowReviewed: a workflow was saved after it was made.
	WorkflowReviewed bool
	// UnmappedMethods counts the payment methods orders used in the last
	// 30 days that have neither an account nor "not paid at checkout".
	UnmappedMethods int
	DismissedAt     *time.Time
}

// Item is one step as the shop has it. Missing names what is still
// lacking; a done step may still name an optional extra (a logo).
type Item struct {
	Step    Step
	Status  Status
	Missing []string
}

// Checklist is the shop's set-up, with only the steps its modules need.
type Checklist struct {
	Items       []Item
	Done, Total int
	// Complete: every step is done.
	Complete    bool
	DismissedAt *time.Time
}

// Build works the checklist out from the facts.
func Build(f Facts) Checklist {
	sales := f.Modules.Enabled(settings.ModuleSales)
	invoices := f.Modules.Enabled(settings.ModuleInvoices)
	financial := f.Modules.Enabled(settings.ModuleFinancial)

	items := []Item{
		missingItem(StepCompany, CompanyMissing(f.Profile)),
		flag(StepTimezone, f.Timezone != ""),
		flag(StepModules, f.ModulesChosen),
		email(f.Email),
	}
	if sales || invoices {
		items = append(items, layout(f.Layouts, f.LayoutLogo))
	}
	if financial {
		items = append(items, flag(StepChart, f.Chart), flag(StepPeriods, f.BookkeepingConfirmed), bank(f.BankAccounts, f.BankFed))
	}
	if invoices {
		items = append(items, flag(StepWorkflow, f.WorkflowReviewed), paymentMethods(f.UnmappedMethods))
	}

	c := Checklist{Items: items, Total: len(items), DismissedAt: f.DismissedAt}
	for _, it := range items {
		if it.Status == Done {
			c.Done++
		}
	}
	c.Complete = c.Done == c.Total
	return c
}

// CompanyMissing lists what the company profile lacks for documents: the
// legal name, a full address, the VAT number (not in the small business
// scheme) and, for a Dutch business, the KVK number.
func CompanyMissing(p *settings.CompanyProfile) []string {
	if p == nil {
		p = &settings.CompanyProfile{}
	}
	var out []string
	if blank(p.LegalName) {
		out = append(out, "legal_name")
	}
	a := p.Address
	if blank(a.Street) || blank(a.PostalCode) || blank(a.City) || blank(a.Country) {
		out = append(out, "address")
	}
	if blank(p.VATNumber) && !p.SmallBusinessScheme {
		out = append(out, "vat_number")
	}
	if blank(p.ChamberOfCommerce) && (a.Country == "" || strings.EqualFold(a.Country, "NL")) {
		out = append(out, "kvk_number")
	}
	return out
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

func flag(s Step, done bool) Item {
	if done {
		return Item{Step: s, Status: Done, Missing: []string{}}
	}
	return Item{Step: s, Status: Todo, Missing: []string{}}
}

func missingItem(s Step, missing []string) Item {
	if len(missing) == 0 {
		return Item{Step: s, Status: Done, Missing: []string{}}
	}
	return Item{Step: s, Status: Todo, Missing: missing}
}

func email(e EmailState) Item {
	switch e {
	case EmailConnected:
		return Item{Step: StepEmail, Status: Done, Missing: []string{}}
	case EmailFailing:
		return Item{Step: StepEmail, Status: Attention, Missing: []string{}}
	}
	return Item{Step: StepEmail, Status: Todo, Missing: []string{}}
}

func layout(n int, logo bool) Item {
	if n == 0 {
		return Item{Step: StepLayout, Status: Todo, Missing: []string{"layout"}}
	}
	if !logo {
		return Item{Step: StepLayout, Status: Done, Missing: []string{"logo"}}
	}
	return Item{Step: StepLayout, Status: Done, Missing: []string{}}
}

func bank(accounts int, fed bool) Item {
	switch {
	case fed:
		return Item{Step: StepBank, Status: Done, Missing: []string{}}
	case accounts == 0:
		return Item{Step: StepBank, Status: Todo, Missing: []string{"account"}}
	}
	return Item{Step: StepBank, Status: Todo, Missing: []string{"transactions"}}
}

func paymentMethods(unmapped int) Item {
	if unmapped > 0 {
		return Item{Step: StepPaymentMethods, Status: Attention, Missing: []string{"unmapped"}}
	}
	return Item{Step: StepPaymentMethods, Status: Done, Missing: []string{}}
}
