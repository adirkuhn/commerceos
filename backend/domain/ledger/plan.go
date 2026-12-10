package ledger

import (
	"github.com/adirkuhn/commerceos/domain/chartscheme"
)

type text struct{ en, nl, pt string }

func (t text) in(language string) string {
	switch language {
	case "nl":
		return t.nl
	case "pt-BR":
		return t.pt
	}
	return t.en
}

// required is the account each role gets: from the Dutch RGS when the
// chart follows it, else these numbers and names.
type required struct {
	role Role
	rgs  string
	code string
	name text
	typ  Type
}

var requiredAccounts = []required{
	{RoleBank, "BLimBanRba", "1100", text{"Bank", "Bank", "Banco"}, LiquidAssets},
	{RoleCash, "BLimKasKas", "1000", text{"Cash", "Kas", "Caixa"}, LiquidAssets},
	{RoleDebtors, "BVorDebHad", "1300", text{"Debtors", "Debiteuren", "Clientes a receber"}, CurrentAssets},
	{RoleCreditors, "BSchCreHac", "1600", text{"Creditors", "Crediteuren", "Fornecedores a pagar"}, CurrentLiabilities},
	{RoleVATPayable, "BSchBepBtw", "1700", text{"VAT to pay", "Te betalen btw", "IVA a pagar"}, CurrentLiabilities},
	{RoleInputVAT, "BSchBepBoo", "1710", text{"Input VAT", "Voorbelasting", "IVA dedutível"}, CurrentLiabilities},
	{RoleSuspense, "BSchTusTov", "1900", text{"To sort out", "Nog uit te zoeken", "A classificar"}, CurrentLiabilities},
	{RoleResult, "BEivOreRvh", "0900", text{"Result for the year", "Resultaat boekjaar", "Resultado do exercício"}, Equity},
	{RoleSales, "WOmzNohOlh", "8000", text{"Sales", "Omzet", "Vendas"}, Revenue},
	{RoleExchangeResult, "WFbeWisWis", "4950", text{"Exchange differences", "Koersverschillen", "Variação cambial"}, FinancialIncome},
	{RolePaymentFees, "WBedAdlTbp", "4960", text{"Payment fees", "Betaalkosten", "Tarifas de pagamento"}, Expenses},
}

// Roles lists every role a chart has an account for.
func Roles() []Role {
	out := make([]Role, len(requiredAccounts))
	for i, r := range requiredAccounts {
		out[i] = r.role
	}
	return out
}

// The sections ticked when a Dutch shop sets up its chart: what a small
// shop selling goods and services, in a shop and online, commonly books
// to -- its till and card payments, stock, fittings and their
// depreciation, staff, interest and bank costs.
var suggested = map[string][]string{
	chartscheme.DutchRGS: {
		"BMvaBei", "BVrdHan", "BLimKas", "BLimBan", "BLimKru", "BVorDeb", "BSchCre", "BSchBep", "BSchOpa", "BSchOvs", "BEivKap",
		"WOmzNoh", "WOmzNod", "WKprInh", "WPerLes", "WPerSol", "WPerPen", "WAfsAmv", "WAfsRvm",
		"WBedHui", "WBedAut", "WBedKan", "WBedVkk", "WBedAea", "WBedAss", "WBedAdl", "WBedAlk", "WFbeRlm", "WFbeRls",
	},
}

// retail are the accounts every chart from scheme gets, whatever sections
// are ticked: what a shop selling goods in a store and online books to
// beyond its uses (issue #3). The scheme's own account where it has one
// -- vouchers outstanding, packaging -- else one of the scheme's
// additions (chartscheme data/*-additions.csv): spoilage, a clearing
// account per payment provider and marketplace, and payment providers'
// transaction costs, which the payment fees use books to.
var retail = map[string][]string{
	chartscheme.DutchRGS: {
		"BVorTusMol", "BVorTusStr", "BVorTusPpl", "BVorTusBol", "BSchOvsVou",
		"WKprInhDvb", "WBedEemVpm", "WBedAdlTbp",
	},
}

// SuggestedSections returns the sections ticked when a shop picks scheme.
func SuggestedSections(scheme string) []string {
	return append([]string(nil), suggested[scheme]...)
}

// headingTypes gives the account type of each RGS heading.
var headingTypes = map[string]Type{
	"BIva": FixedAssets, "BMva": FixedAssets, "BVas": FixedAssets, "BFva": FixedAssets,
	"BVrd": CurrentAssets, "BPro": CurrentAssets, "BVor": CurrentAssets, "BEff": CurrentAssets,
	"BLim": LiquidAssets,
	"BEiv": Equity,
	"BVrz": Provisions,
	"BLas": LongTermLiabilities,
	"BSch": CurrentLiabilities,
	"WOmz": Revenue, "WOvb": Revenue,
	"WKpr": CostOfSales, "WWiv": CostOfSales,
	"WPer": Expenses, "WAfs": Expenses, "WWvi": Expenses, "WBwv": Expenses, "WBed": Expenses,
	"WVkf": Expenses, "WAkf": Expenses,
	"WFbe": FinancialIncome, "WOvt": FinancialIncome, "WVhe": FinancialIncome, "WWfa": FinancialIncome,
	"WRed": FinancialIncome, "WAad": FinancialIncome, "WNer": FinancialIncome, "WMfo": FinancialIncome,
	"WBel": Taxes,
}

// TypeOfHeading returns the account type of an RGS heading.
func TypeOfHeading(code string) Type { return headingTypes[code] }

// Plan returns the accounts a shop starts with: one per role (every role
// of AllRoles for a scheme, the core Roles for an empty chart), plus the
// basic accounts of each chosen section of scheme. scheme "" is an empty
// chart, which has no sections. Names of the role accounts in an empty
// chart follow language; a scheme's accounts keep the scheme's names.
func Plan(scheme string, sections []string, language string) ([]Account, error) {
	if scheme == "" {
		if len(sections) > 0 {
			return nil, ErrUnknownSection
		}
		out := make([]Account, 0, len(requiredAccounts))
		for _, r := range requiredAccounts {
			out = append(out, Account{Code: r.code, Name: r.name.in(language), Type: r.typ, Role: r.role})
		}
		return positioned(out), nil
	}
	s, ok := chartscheme.Lookup(scheme)
	if !ok {
		return nil, ErrUnknownScheme
	}
	var out []Account
	taken := map[string]bool{}
	add := func(it chartscheme.Item, role Role) {
		if taken[it.Code] {
			return
		}
		taken[it.Code] = true
		out = append(out, Account{Code: it.Reference, Name: it.Name, Type: typeOf(s, it), Taxonomy: it.Taxonomy(), Role: role})
	}
	// A scheme has an account for every role, the stock and fixed asset
	// ones too: none of the books' uses starts empty.
	for _, set := range [][]required{requiredAccounts, stockAccounts, assetAccounts} {
		for _, r := range set {
			it, ok := s.Item(r.rgs)
			if !ok {
				return nil, ErrUnknownSection
			}
			add(it, r.role)
		}
	}
	for _, code := range retail[scheme] {
		it, ok := s.Item(code)
		if !ok {
			return nil, ErrUnknownSection
		}
		add(it, "")
	}
	for _, code := range sections {
		sec, ok := s.Item(code)
		if !ok || sec.Level != 3 {
			return nil, ErrUnknownSection
		}
		for _, it := range s.Accounts(code) {
			add(it, "")
		}
	}
	return positioned(out), nil
}

// typeOf walks up to the item's heading (level 2).
func typeOf(s *chartscheme.Scheme, it chartscheme.Item) Type {
	for it.Level > 2 {
		parent, ok := s.Item(it.Parent)
		if !ok {
			break
		}
		it = parent
	}
	return TypeOfHeading(it.Code)
}

func positioned(accounts []Account) []Account {
	for i := range accounts {
		accounts[i].Position = i
	}
	return accounts
}

// ImportPlan is the chart a shop starts with when its ledger accounts come
// in from another bookkeeping program: one account per role, each with its
// RGS code, so an imported account with the same code (or number, or
// name) is taken as it rather than added beside it.
func ImportPlan(language string) []Account {
	rgs, _ := chartscheme.Lookup(chartscheme.DutchRGS)
	out := make([]Account, 0, len(requiredAccounts))
	for _, r := range requiredAccounts {
		taxonomy := r.rgs
		if it, ok := rgs.Item(r.rgs); ok {
			taxonomy = it.Taxonomy()
		}
		out = append(out, Account{Code: r.code, Name: r.name.in(language), Type: r.typ, Role: r.role, Taxonomy: taxonomy})
	}
	return positioned(out)
}
