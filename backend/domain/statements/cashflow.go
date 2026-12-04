package statements

import (
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

// CashCategory is where money on a cash or bank account came from or
// went to, read from the other side of its journal entry.
type CashCategory string

const (
	CashCustomers CashCategory = "customers"
	CashSuppliers CashCategory = "suppliers"
	CashVAT       CashCategory = "vat"
	CashRevenue   CashCategory = "revenue"
	CashExpenses  CashCategory = "expenses"
	CashInvesting CashCategory = "investing"
	CashFinancing CashCategory = "financing"
	CashUnmatched CashCategory = "unmatched"
	CashOther     CashCategory = "other"
	// CashTransfers is money moved between the shop's own cash and bank
	// accounts; in the total it comes in as much as it goes out.
	CashTransfers CashCategory = "transfers"
)

// CashCategories is the order the cash flow lists its lines in.
var CashCategories = []CashCategory{CashCustomers, CashSuppliers, CashRevenue, CashExpenses, CashVAT,
	CashInvesting, CashFinancing, CashTransfers, CashUnmatched, CashOther}

// CashFlowLine is the money in and out (both positive) of one category.
type CashFlowLine struct {
	Category CashCategory
	In, Out  int64
}

// CashAccount is one cash or bank account's flow over the period: the
// balance it opened with, what came in and went out per category, and
// the balance it closed with (Opening + In - Out).
type CashAccount struct {
	AccountID string
	Code      string
	Name      string
	Opening   int64
	Closing   int64
	In, Out   int64
	Lines     []CashFlowLine
}

// CashFlow is the money of the shop's cash and bank accounts over a
// period, by where it came from and went to (the direct method). Total
// adds the accounts up.
type CashFlow struct {
	Range    Range
	Accounts []CashAccount
	Total    CashAccount
}

// cashOf classifies the other side of a cash line by its account.
func cashOf(a ledger.Account, ok bool) CashCategory {
	if !ok {
		return CashOther
	}
	switch a.Role {
	case ledger.RoleDebtors:
		return CashCustomers
	case ledger.RoleCreditors:
		return CashSuppliers
	case ledger.RoleVATPayable, ledger.RoleInputVAT:
		return CashVAT
	case ledger.RoleSuspense:
		return CashUnmatched
	}
	switch a.Type {
	case ledger.LiquidAssets:
		return CashTransfers
	case ledger.Revenue:
		return CashRevenue
	case ledger.CostOfSales, ledger.Expenses, ledger.Taxes:
		return CashExpenses
	case ledger.FixedAssets:
		return CashInvesting
	case ledger.Equity, ledger.Provisions, ledger.LongTermLiabilities:
		return CashFinancing
	}
	return CashOther
}

// cashAcc collects one account's flow while the entries are read.
type cashAcc struct {
	CashAccount
	by map[CashCategory]*CashFlowLine
}

func (c *cashAcc) add(cat CashCategory, amount int64) {
	if amount == 0 {
		return
	}
	l, ok := c.by[cat]
	if !ok {
		l = &CashFlowLine{Category: cat}
		c.by[cat] = l
	}
	if amount > 0 {
		l.In += amount
		c.In += amount
	} else {
		l.Out -= amount
		c.Out -= amount
	}
}

func (c *cashAcc) done() CashAccount {
	out := c.CashAccount
	out.Closing = out.Opening + out.In - out.Out
	for _, cat := range CashCategories {
		if l, ok := c.by[cat]; ok {
			out.Lines = append(out.Lines, *l)
		}
	}
	return out
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// NewCashFlow builds the cash flow of r from the cash and bank accounts'
// balances before it (opening: every line up to the day before) and the
// entries dated in it. A cash line is classified by the entry's other
// lines; when an entry moves more than one cash account, the account
// whose amount carries the entry's net takes the other lines and the
// rest counts as a transfer, so every account still adds up.
func NewCashFlow(r Range, chart []ledger.Account, opening []journal.Balance, entries []journal.Entry) CashFlow {
	byID := map[string]ledger.Account{}
	accs := map[string]*cashAcc{}
	get := func(id string) *cashAcc {
		a, ok := accs[id]
		if !ok {
			ac := byID[id]
			a = &cashAcc{CashAccount: CashAccount{AccountID: id, Code: ac.Code, Name: ac.Name}, by: map[CashCategory]*CashFlowLine{}}
			accs[id] = a
		}
		return a
	}
	for _, a := range chart {
		byID[a.ID] = a
	}
	isCash := func(id string) bool { a, ok := byID[id]; return ok && a.Type == ledger.LiquidAssets }
	for _, b := range opening {
		if isCash(b.AccountID) && b.ClosingMinor() != 0 {
			get(b.AccountID).Opening += b.ClosingMinor()
		}
	}
	for _, e := range entries {
		var cash, other []journal.Line
		var net int64
		for _, l := range e.Lines {
			if isCash(l.AccountID) {
				cash = append(cash, l)
				net += l.AmountMinor
			} else {
				other = append(other, l)
			}
		}
		if len(cash) == 0 {
			continue
		}
		if len(other) == 0 {
			for _, l := range cash {
				get(l.AccountID).add(CashTransfers, l.AmountMinor)
			}
			continue
		}
		carrier := 0
		for i, l := range cash {
			sameSide := (l.AmountMinor >= 0) == (net >= 0)
			best := cash[carrier]
			if sameSide && ((best.AmountMinor >= 0) != (net >= 0) || abs(l.AmountMinor) > abs(best.AmountMinor)) {
				carrier = i
			}
		}
		for i, l := range cash {
			a := get(l.AccountID)
			if i != carrier {
				a.add(CashTransfers, l.AmountMinor)
				continue
			}
			for _, o := range other {
				ac, ok := byID[o.AccountID]
				a.add(cashOf(ac, ok), -o.AmountMinor)
			}
			a.add(CashTransfers, l.AmountMinor-net)
		}
	}
	out := CashFlow{Range: r, Total: CashAccount{}}
	total := &cashAcc{by: map[CashCategory]*CashFlowLine{}}
	for _, ac := range ordered(chart) {
		a, ok := accs[ac.ID]
		if !ok {
			continue
		}
		done := a.done()
		out.Accounts = append(out.Accounts, done)
		total.Opening += done.Opening
		for _, l := range done.Lines {
			total.add(l.Category, l.In)
			total.add(l.Category, -l.Out)
		}
	}
	out.Total = total.done()
	return out
}
