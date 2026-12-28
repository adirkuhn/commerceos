// Package incometax is what an owner of a VOF or eenmanszaak copies into
// their income-tax return (aangifte inkomstenbelasting, "winst uit
// onderneming"): the business's balance sheet and profit and loss in the
// return's lines, the partner's share of the profit with their fiscal
// corrections, and their capital over the year. It shows values; it files
// nothing.
package incometax

import (
	"strings"

	"github.com/adirkuhn/commerceos/domain/ledger"
)

// Line is a line of the return's balance sheet or profit and loss.
type Line string

// The balance sheet's lines, assets then liabilities, in the return's order.
const (
	IntangibleFixedAssets Line = "intangible_fixed_assets"
	TangibleFixedAssets   Line = "tangible_fixed_assets"
	FinancialFixedAssets  Line = "financial_fixed_assets"
	Stock                 Line = "stock"
	WorkInProgress        Line = "work_in_progress"
	TradeReceivables      Line = "trade_receivables"
	OtherReceivables      Line = "other_receivables"
	Securities            Line = "securities"
	Cash                  Line = "cash"

	Equity        Line = "equity"
	Provisions    Line = "provisions"
	LongTermDebt  Line = "long_term_debt"
	TradePayables Line = "trade_payables"
	OtherPayables Line = "other_payables"
)

// The profit and loss's lines: income, then costs.
const (
	Turnover    Line = "turnover"
	OtherIncome Line = "other_income"
	Financial   Line = "financial"

	CostOfGoods  Line = "cost_of_goods"
	Personnel    Line = "personnel"
	Depreciation Line = "depreciation"
	Housing      Line = "housing"
	Vehicles     Line = "vehicles"
	Selling      Line = "selling"
	OtherCosts   Line = "other_costs"
)

var (
	assetLines     = []Line{IntangibleFixedAssets, TangibleFixedAssets, FinancialFixedAssets, Stock, WorkInProgress, TradeReceivables, OtherReceivables, Securities, Cash}
	liabilityLines = []Line{Equity, Provisions, LongTermDebt, TradePayables, OtherPayables}
	incomeLines    = []Line{Turnover, OtherIncome, Financial}
	costLines      = []Line{CostOfGoods, Personnel, Depreciation, Housing, Vehicles, Selling, OtherCosts}
)

// byTaxonomy maps an RGS code's start to its line, the longest start first
// wins (BVorDeb before BVor).
var byTaxonomy = []struct {
	prefix string
	line   Line
}{
	{"bvordeb", TradeReceivables}, {"bschcre", TradePayables},
	{"wbedhui", Housing}, {"wbedaut", Vehicles}, {"wbedtra", Vehicles}, {"wbedvkk", Selling},
	{"biva", IntangibleFixedAssets}, {"bmva", TangibleFixedAssets}, {"bfva", FinancialFixedAssets},
	{"bvrd", Stock}, {"bpro", WorkInProgress}, {"bvor", OtherReceivables}, {"beff", Securities},
	{"blim", Cash}, {"beiv", Equity}, {"bvrz", Provisions}, {"blas", LongTermDebt}, {"bsch", OtherPayables},
	{"womz", Turnover}, {"wkpr", CostOfGoods}, {"wper", Personnel}, {"wafs", Depreciation},
	{"wfbe", Financial}, {"wbed", OtherCosts},
}

// byType is an account's line when its RGS code says none.
var byType = map[ledger.Type]Line{
	ledger.FixedAssets: TangibleFixedAssets, ledger.CurrentAssets: OtherReceivables, ledger.LiquidAssets: Cash,
	ledger.Equity: Equity, ledger.Provisions: Provisions, ledger.LongTermLiabilities: LongTermDebt,
	ledger.CurrentLiabilities: OtherPayables, ledger.Revenue: Turnover, ledger.CostOfSales: CostOfGoods,
	ledger.Expenses: OtherCosts, ledger.FinancialIncome: Financial, ledger.Taxes: OtherCosts,
}

func profitAndLossLine(l Line) bool {
	for _, x := range incomeLines {
		if x == l {
			return true
		}
	}
	for _, x := range costLines {
		if x == l {
			return true
		}
	}
	return false
}

// LineOf is the line an account is in: by its RGS code, or by its type
// (byType true) when it has none, or one of the other statement.
func LineOf(a ledger.Account) (line Line, viaType bool) {
	tax := strings.ToLower(a.Taxonomy)
	for _, m := range byTaxonomy {
		if strings.HasPrefix(tax, m.prefix) {
			if profitAndLossLine(m.line) == a.Type.ProfitAndLoss() {
				return m.line, false
			}
			break
		}
	}
	return byType[a.Type], true
}
