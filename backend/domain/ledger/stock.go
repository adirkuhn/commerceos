package ledger

import (
	"strconv"

	"github.com/adirkuhn/commerceos/domain/chartscheme"
	"github.com/adirkuhn/commerceos/domain/errs"
)

// The roles a shop needs once it keeps its stock value in the books. A
// chart set up before gets them when the shop switches that on.
const (
	// RoleStock holds the value of the goods on hand.
	RoleStock Role = "stock"
	// RoleGoodsReceived holds goods received on a purchase order whose
	// invoice is still to come.
	RoleGoodsReceived Role = "goods_received"
	// RoleCostOfSales takes the cost of the goods sold.
	RoleCostOfSales Role = "cost_of_sales"
	// RoleStockDifferences takes write-offs and count differences.
	RoleStockDifferences Role = "stock_differences"
	// RolePriceDifferences takes the difference between what goods were
	// received at and what the supplier invoiced.
	RolePriceDifferences Role = "price_differences"
)

var (
	ErrStockAccountUnknown = errs.New("STOCK_ACCOUNT_UNKNOWN", "the account picked for the stock books is not in the chart")
	ErrStockAccountTaken   = errs.New("STOCK_ACCOUNT_HAS_ROLE", "the account picked for the stock books already has another use")
)

var stockAccounts = []required{
	{RoleStock, "BVrdHanVoo", "3000", text{"Stock", "Voorraad handelsgoederen", "Estoque"}, CurrentAssets},
	{RoleGoodsReceived, "BSchOpaNto", "1620", text{"Goods received, invoice to come", "Nog te ontvangen facturen", "Mercadorias recebidas a faturar"}, CurrentLiabilities},
	{RoleCostOfSales, "WKprInhInh", "7000", text{"Cost of goods sold", "Inkoopwaarde van de omzet", "Custo das mercadorias vendidas"}, CostOfSales},
	{RoleStockDifferences, "WKprInhVrv", "7010", text{"Stock differences", "Voorraadverschillen", "Diferenças de estoque"}, CostOfSales},
	{RolePriceDifferences, "WKprInhPrv", "7020", text{"Purchase price differences", "Prijsverschillen inkoop", "Diferenças de preço de compra"}, CostOfSales},
}

// StockRoles lists the roles the stock books need, in the order shown.
func StockRoles() []Role {
	out := make([]Role, len(stockAccounts))
	for i, r := range stockAccounts {
		out[i] = r.role
	}
	return out
}

// IsStockRole reports whether r is one of StockRoles.
func IsStockRole(r Role) bool {
	for _, s := range stockAccounts {
		if s.role == r {
			return true
		}
	}
	return false
}

// StockSetup is what a chart needs to keep stock in the books: existing
// accounts that take a role (account id per role), and accounts to add.
type StockSetup struct {
	Assign map[Role]string
	Create []Account
}

// None reports whether the chart already has every stock role.
func (s StockSetup) None() bool { return len(s.Assign) == 0 && len(s.Create) == 0 }

// PlanStockAccounts works out how chart gets the stock roles it lacks.
// picks names an existing account per role; a role neither picked nor
// held goes to the chart's account with that role's RGS code when the
// chart follows RGS (scheme), else to a new account. A role already held
// keeps its account unless picked otherwise.
func PlanStockAccounts(chart []Account, picks map[Role]string, scheme, language string) (StockSetup, error) {
	return planRoleAccounts(stockAccounts, ErrStockAccountUnknown, ErrStockAccountTaken, chart, picks, scheme, language)
}

// planRoleAccounts works out how chart gets the roles of set it lacks
// (see PlanStockAccounts); unknown and taken are the refusals of a pick.
func planRoleAccounts(set []required, unknown, taken error, chart []Account, picks map[Role]string, scheme, language string) (StockSetup, error) {
	inSet := func(r Role) bool {
		for _, s := range set {
			if s.role == r {
				return true
			}
		}
		return false
	}
	out := StockSetup{Assign: map[Role]string{}}
	byID := map[string]Account{}
	held := map[Role]string{}
	byTaxonomy := map[string]Account{}
	codes := map[string]bool{}
	for _, a := range chart {
		byID[a.ID] = a
		if a.Role != "" {
			held[a.Role] = a.ID
		}
		if a.Taxonomy != "" {
			byTaxonomy[a.Taxonomy] = a
		}
		codes[a.Code] = true
	}
	for role, id := range picks {
		if !inSet(role) {
			continue
		}
		a, ok := byID[id]
		if !ok {
			return StockSetup{}, unknown
		}
		if a.Role != "" && a.Role != role {
			return StockSetup{}, taken
		}
	}
	rgs, _ := chartscheme.Lookup(scheme)
	used := map[string]bool{}
	for _, r := range set {
		if id, ok := picks[r.role]; ok {
			if used[id] {
				return StockSetup{}, taken
			}
			used[id] = true
			if held[r.role] != id {
				out.Assign[r.role] = id
			}
			continue
		}
		if _, ok := held[r.role]; ok {
			continue
		}
		if a, ok := byTaxonomy[r.rgs]; ok && a.Role == "" && !used[a.ID] {
			used[a.ID] = true
			out.Assign[r.role] = a.ID
			continue
		}
		acc := Account{Code: r.code, Name: r.name.in(language), Type: r.typ, Role: r.role}
		if rgs != nil && scheme == chartscheme.DutchRGS {
			if it, ok := rgs.Item(r.rgs); ok {
				acc.Code, acc.Name, acc.Taxonomy = it.Reference, it.Name, it.Taxonomy()
			}
		}
		acc.Code = freeCode(acc.Code, codes)
		codes[acc.Code] = true
		out.Create = append(out.Create, acc)
	}
	if len(out.Assign) == 0 {
		out.Assign = nil
	}
	return out, nil
}

// freeCode is code, or the first number after it not in the chart.
func freeCode(code string, taken map[string]bool) string {
	if !taken[code] {
		return code
	}
	n, err := strconv.Atoi(code)
	if err != nil {
		for i := 2; ; i++ {
			c := code + "-" + strconv.Itoa(i)
			if !taken[c] {
				return c
			}
		}
	}
	for i := n + 1; ; i++ {
		c := strconv.Itoa(i)
		if !taken[c] {
			return c
		}
	}
}
