package mbimport

import (
	"math/big"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/vat"
)

var (
	ErrNotAnAmount = errs.New("MONEYBIRD_IMPORT_NOT_AN_AMOUNT", "an amount from Moneybird could not be read")
	ErrNotADate    = errs.New("MONEYBIRD_IMPORT_NOT_A_DATE", "a date from Moneybird could not be read")
)

// scaled reads a decimal ("12.50", "-3", "1,5") as a whole number of
// 1/scale units, rounded half away from zero.
func scaled(d Decimal, scale int64) (int64, error) {
	s := strings.ReplaceAll(strings.TrimSpace(string(d)), ",", ".")
	if s == "" {
		return 0, nil
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return 0, ErrNotAnAmount
	}
	r.Mul(r, new(big.Rat).SetInt64(scale))
	num, den := r.Num(), r.Denom()
	q, m := new(big.Int).QuoRem(num, den, new(big.Int))
	// Half away from zero: compare twice the remainder with the divisor.
	if new(big.Int).Mul(new(big.Int).Abs(m), big.NewInt(2)).Cmp(den) >= 0 {
		if num.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	if !q.IsInt64() {
		return 0, ErrNotAnAmount
	}
	return q.Int64(), nil
}

// Minor reads an amount in cents. Moneybird keeps prices with up to six
// decimals; they are rounded to cents.
func Minor(d Decimal) (int64, error) { return scaled(d, 100) }

// Milli reads a quantity in thousandths; an empty quantity is one.
func Milli(d Decimal) (int64, error) {
	if strings.TrimSpace(string(d)) == "" {
		return 1000, nil
	}
	return scaled(d, 1000)
}

// BasisPoints reads a percentage ("21.0") as basis points (2100).
func BasisPoints(d Decimal) (int, error) {
	n, err := scaled(d, 100)
	return int(n), err
}

// Date reads a yyyy-mm-dd date.
func Date(s string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, ErrNotADate
	}
	return t, nil
}

// LedgerType is the account type a Moneybird account type becomes; ok is
// false for the types that are not categories here (bank accounts are the
// financial accounts' own).
func LedgerType(accountType string) (ledger.Type, bool) {
	switch accountType {
	case "non_current_assets":
		return ledger.FixedAssets, true
	case "current_assets":
		return ledger.CurrentAssets, true
	case "equity":
		return ledger.Equity, true
	case "provisions":
		return ledger.Provisions, true
	case "non_current_liabilities":
		return ledger.LongTermLiabilities, true
	case "current_liabilities":
		return ledger.CurrentLiabilities, true
	case "revenue":
		return ledger.Revenue, true
	case "direct_costs":
		return ledger.CostOfSales, true
	case "expenses":
		return ledger.Expenses, true
	case "other_income_expenses":
		return ledger.FinancialIncome, true
	}
	return "", false
}

// MatchAccount finds the chart's account for a Moneybird one: the same RGS
// code first, then the same account number, then the same name.
func MatchAccount(chart []ledger.Account, a LedgerAccount) (string, bool) {
	if a.Taxonomy != nil && a.Taxonomy.Code != "" {
		for _, c := range chart {
			if strings.EqualFold(c.Taxonomy, a.Taxonomy.Code) {
				return c.ID, true
			}
		}
	}
	if code := Text(a.AccountID); code != "" {
		for _, c := range chart {
			if c.Code == code {
				return c.ID, true
			}
		}
	}
	for _, c := range chart {
		if strings.EqualFold(strings.TrimSpace(c.Name), strings.TrimSpace(a.Name)) {
			return c.ID, true
		}
	}
	return "", false
}

// NewAccount is the account added for a Moneybird one the chart lacks: its
// number when free, else the next free number after the chart's highest.
func NewAccount(chart []ledger.Account, a LedgerAccount, t ledger.Type) ledger.Account {
	code := Text(a.AccountID)
	taken := map[string]bool{}
	highest := big.NewInt(0)
	for _, c := range chart {
		taken[c.Code] = true
		if n, ok := new(big.Int).SetString(c.Code, 10); ok && n.Cmp(highest) > 0 {
			highest = n
		}
	}
	if code == "" || taken[code] {
		code = new(big.Int).Add(highest, big.NewInt(1)).String()
	}
	out := ledger.Account{Code: code, Name: strings.TrimSpace(a.Name), Type: t, Position: len(chart)}
	if a.Taxonomy != nil {
		out.Taxonomy = a.Taxonomy.Code
	}
	return out
}

// VATKind is the kind of VAT code a Moneybird tax rate maps to.
func VATKind(taxRateType string) vat.Kind {
	switch taxRateType {
	case "purchase_invoice":
		return vat.Purchase
	case "general_journal_document":
		return vat.Journal
	}
	return vat.Sales
}

// MatchVATCode finds the shop's VAT code for a Moneybird tax rate: the
// same kind and rate, an OSS code of the rate's country when it names a
// country other than the shop's own. ambiguous is true when more than one
// code fits (such as the 0% codes): the first by position is taken.
func MatchVATCode(codes []vat.Code, r TaxRate, home string) (id string, ambiguous, ok bool) {
	rate, err := BasisPoints(r.Percentage)
	if err != nil {
		return "", false, false
	}
	kind := VATKind(r.TaxRateType)
	country := strings.ToUpper(Text(r.Country))
	if strings.EqualFold(country, home) {
		country = ""
	}
	var fits []vat.Code
	for _, c := range codes {
		if c.Active && c.Kind == kind && c.RateBasisPoints == rate && strings.EqualFold(c.Country, country) {
			fits = append(fits, c)
		}
	}
	if len(fits) == 0 {
		return "", false, false
	}
	best := fits[0]
	for _, c := range fits[1:] {
		if c.Position < best.Position {
			best = c
		}
	}
	return best.ID, len(fits) > 1, true
}
