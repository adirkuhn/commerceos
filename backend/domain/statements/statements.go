// Package statements builds the shop's financial statements -- the
// balance sheet, the profit and loss account and the ageing of what
// customers owe and what is owed to suppliers -- from the journal's
// balances and the open documents. One or two columns: a statement and
// the one it is compared with.
package statements

import (
	"time"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

// Heading is the standard chart heading an account falls under, such as
// RGS "BLim" (liquid assets); empty for an account without one.
type Heading struct {
	Code string
	Name string
}

// Headings finds the heading of an account's taxonomy code.
type Headings func(taxonomy string) (Heading, bool)

// Row is one account, with an amount per column.
type Row struct {
	AccountID string
	Code      string
	Name      string
	// Taxonomy is the account's code in the chart scheme (RGS), if any.
	Taxonomy string
	Amounts  []int64
}

// Group is the accounts under one heading.
type Group struct {
	Heading Heading
	Rows    []Row
	Totals  []int64
}

// Section is the accounts of one type, grouped by heading in chart
// order.
type Section struct {
	Type   ledger.Type
	Groups []Group
	Totals []int64
}

var (
	assetTypes     = []ledger.Type{ledger.FixedAssets, ledger.CurrentAssets, ledger.LiquidAssets}
	liabilityTypes = []ledger.Type{ledger.Equity, ledger.Provisions, ledger.LongTermLiabilities, ledger.CurrentLiabilities}
	incomeTypes    = map[ledger.Type]bool{ledger.Revenue: true, ledger.FinancialIncome: true}
)

// BalanceSheet is what the shop owns and owes on each date. Result is
// the profit not yet closed into equity; with it, equity and liabilities
// equal the assets.
type BalanceSheet struct {
	Dates       []time.Time
	Assets      []Section
	Liabilities []Section
	Result      []int64
	// OpenYears is Result per year not closed yet, newest first.
	OpenYears        []OpenYear
	TotalAssets      []int64
	TotalLiabilities []int64
}

// Balanced says whether the assets equal equity, liabilities and result
// in every column.
func (b BalanceSheet) Balanced() bool {
	for i := range b.TotalAssets {
		if b.TotalAssets[i] != b.TotalLiabilities[i] {
			return false
		}
	}
	return true
}

// NewBalanceSheet builds the balance sheet from each date's trial
// balance (every line up to and including the date: an account's
// closing balance is its balance on that date). Assets show debit
// balances as positive, equity and liabilities credit balances.
func NewBalanceSheet(dates []time.Time, chart []ledger.Account, headings Headings, columns ...[]journal.Balance) BalanceSheet {
	cl := closings(columns)
	out := BalanceSheet{Dates: dates,
		Assets:      sections(assetTypes, chart, headings, cl, 1),
		Liabilities: sections(liabilityTypes, chart, headings, cl, -1),
		Result:      make([]int64, len(columns)), TotalAssets: make([]int64, len(columns)), TotalLiabilities: make([]int64, len(columns)),
	}
	for _, a := range chart {
		if a.Type.ProfitAndLoss() {
			for i, c := range cl {
				out.Result[i] -= c[a.ID]
			}
		}
	}
	for i := range columns {
		for _, s := range out.Assets {
			out.TotalAssets[i] += s.Totals[i]
		}
		for _, s := range out.Liabilities {
			out.TotalLiabilities[i] += s.Totals[i]
		}
		out.TotalLiabilities[i] += out.Result[i]
	}
	return out
}

// Range is a period of the profit and loss account.
type Range struct{ From, To time.Time }

// ProfitAndLoss is what the shop earned and spent in each period.
// Revenue and financial income show credits as positive, costs debits;
// GrossMargin is revenue less cost of sales, Result the profit (below
// zero a loss).
type ProfitAndLoss struct {
	Ranges      []Range
	Sections    []Section
	GrossMargin []int64
	Result      []int64
}

// NewProfitAndLoss builds the account from each period's movements on
// the profit-and-loss accounts (the year's closing entry left out).
func NewProfitAndLoss(ranges []Range, chart []ledger.Account, headings Headings, columns ...[]journal.Balance) ProfitAndLoss {
	mv := movements(columns)
	out := ProfitAndLoss{Ranges: ranges, GrossMargin: make([]int64, len(columns)), Result: make([]int64, len(columns))}
	for _, t := range ledger.ProfitAndLossTypes {
		sign := int64(1)
		if incomeTypes[t] {
			sign = -1
		}
		ss := sections([]ledger.Type{t}, chart, headings, mv, sign)
		if len(ss) == 0 {
			continue
		}
		s := ss[0]
		for i := range columns {
			switch t {
			case ledger.Revenue:
				out.GrossMargin[i] += s.Totals[i]
			case ledger.CostOfSales:
				out.GrossMargin[i] -= s.Totals[i]
			}
			if incomeTypes[t] {
				out.Result[i] += s.Totals[i]
			} else {
				out.Result[i] -= s.Totals[i]
			}
		}
		out.Sections = append(out.Sections, s)
	}
	return out
}

// closings is each column's balance per account at its end.
func closings(columns [][]journal.Balance) []map[string]int64 {
	out := make([]map[string]int64, len(columns))
	for i, col := range columns {
		out[i] = map[string]int64{}
		for _, b := range col {
			out[i][b.AccountID] += b.ClosingMinor()
		}
	}
	return out
}

// movements is each column's debits less credits per account.
func movements(columns [][]journal.Balance) []map[string]int64 {
	out := make([]map[string]int64, len(columns))
	for i, col := range columns {
		out[i] = map[string]int64{}
		for _, b := range col {
			out[i][b.AccountID] += b.DebitMinor - b.CreditMinor
		}
	}
	return out
}

// sections lays the accounts of types out in the chart's order, one
// section per type with an amount, grouped by heading; sign turns the
// balances the way the statement shows them.
func sections(types []ledger.Type, chart []ledger.Account, headings Headings, cols []map[string]int64, sign int64) []Section {
	var out []Section
	for _, t := range types {
		s := Section{Type: t, Totals: make([]int64, len(cols))}
		at := map[string]int{}
		for _, a := range ordered(chart) {
			if a.Type != t {
				continue
			}
			row := Row{AccountID: a.ID, Code: a.Code, Name: a.Name, Taxonomy: a.Taxonomy, Amounts: make([]int64, len(cols))}
			seen := false
			for i, c := range cols {
				row.Amounts[i] = sign * c[a.ID]
				seen = seen || row.Amounts[i] != 0
			}
			if !seen {
				continue
			}
			var h Heading
			if a.Taxonomy != "" && headings != nil {
				h, _ = headings(a.Taxonomy)
			}
			g, ok := at[h.Code]
			if !ok {
				g = len(s.Groups)
				at[h.Code] = g
				s.Groups = append(s.Groups, Group{Heading: h, Totals: make([]int64, len(cols))})
			}
			s.Groups[g].Rows = append(s.Groups[g].Rows, row)
			for i, v := range row.Amounts {
				s.Groups[g].Totals[i] += v
				s.Totals[i] += v
			}
		}
		if len(s.Groups) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// ordered is the chart by position, then code.
func ordered(chart []ledger.Account) []ledger.Account {
	out := append([]ledger.Account(nil), chart...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && less(out[j], out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func less(a, b ledger.Account) bool {
	if a.Position != b.Position {
		return a.Position < b.Position
	}
	return a.Code < b.Code
}
