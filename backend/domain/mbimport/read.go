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
	r, ok, err := ratOf(d)
	if err != nil || !ok {
		return 0, err
	}
	return rounded(r.Mul(r, new(big.Rat).SetInt64(scale)))
}

// ratOf reads a decimal exactly; false for an empty one.
func ratOf(d Decimal) (*big.Rat, bool, error) {
	s := strings.ReplaceAll(strings.TrimSpace(string(d)), ",", ".")
	if s == "" {
		return nil, false, nil
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, false, ErrNotAnAmount
	}
	return r, true, nil
}

// rounded is r to a whole number, half away from zero.
func rounded(r *big.Rat) (int64, error) {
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

// E4 reads an amount in ten-thousandths of the currency, rounded half
// away from zero: a unit price such as 1.879 per litre is 18790.
func E4(d Decimal) (int64, error) { return scaled(d, 10000) }

// RateMicros is the exchange rate Moneybird used for an amount it also
// keeps in the administration's currency (base): units of the amount's
// currency per one unit of base, in millionths, as fx keeps rates. False
// when either is missing or zero.
func RateMicros(amount, base Decimal) (int64, bool) {
	a, errA := Minor(amount)
	b, errB := Minor(base)
	if errA != nil || errB != nil || a == 0 || b == 0 {
		return 0, false
	}
	if a < 0 {
		a = -a
	}
	if b < 0 {
		b = -b
	}
	return (a*1_000_000 + b/2) / b, true
}

// IsZero says the amount is nothing in cents (an unreadable one is not).
func (d Decimal) IsZero() bool {
	n, err := Minor(d)
	return err == nil && n == 0
}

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

// MatchAccount finds the chart's account for an imported one, so an
// import never adds a second account for one already in the chart: the
// same account number, unless the two name different RGS codes (the
// number then means another account in the shop's chart scheme); else
// the same RGS code (the same type first, the same number first); else
// the same name of the same type. An archived account is matched too: it
// is the same account. A type of the imported account that is not known
// does not stop a match.
func MatchAccount(chart []ledger.Account, a LedgerAccount) (string, bool) {
	t, typed := LedgerType(a.AccountType)
	sameType := func(c ledger.Account) bool { return !typed || c.Type == t }
	rgs := ""
	if a.Taxonomy != nil {
		rgs = strings.TrimSpace(a.Taxonomy.Code)
	}
	code := Text(a.AccountID)
	if code != "" {
		for _, c := range chart {
			if c.Code == code && (rgs == "" || c.Taxonomy == "" || strings.EqualFold(c.Taxonomy, rgs)) {
				return c.ID, true
			}
		}
	}
	if rgs != "" {
		best, rank := "", -1
		for _, c := range chart {
			if !strings.EqualFold(c.Taxonomy, rgs) {
				continue
			}
			r := 0
			if sameType(c) {
				r += 2
			}
			if c.Code == code {
				r++
			}
			if r > rank {
				best, rank = c.ID, r
			}
		}
		if best != "" {
			return best, true
		}
	}
	for _, c := range chart {
		if sameType(c) && strings.EqualFold(strings.TrimSpace(c.Name), strings.TrimSpace(a.Name)) {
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
