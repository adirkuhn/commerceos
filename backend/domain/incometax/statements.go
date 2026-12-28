package incometax

import "github.com/adirkuhn/commerceos/domain/ledger"

// BalanceAccount is an account in a balance-sheet line, on the day
// before the year starts and on its last day.
type BalanceAccount struct {
	AccountID  string
	Code       string
	Name       string
	ByType     bool
	StartMinor int64
	EndMinor   int64
}

// BalanceLine is a line of the return's balance sheet: assets debit
// positive, liabilities and equity credit positive.
type BalanceLine struct {
	Key        Line
	StartMinor int64
	EndMinor   int64
	Accounts   []BalanceAccount
}

// Balance is the business's balance sheet at the start and the end of a
// year. The result of a year not closed yet is in the equity line
// (UnclosedResult*), so the two sides are equal.
type Balance struct {
	Assets                   []BalanceLine
	Liabilities              []BalanceLine
	AssetsStartMinor         int64
	AssetsEndMinor           int64
	LiabilitiesStartMinor    int64
	LiabilitiesEndMinor      int64
	UnclosedResultStartMinor int64
	UnclosedResultEndMinor   int64
}

// NewBalance lays the chart's balances (debit positive) on the day before
// the year and on its last day out in the return's lines.
func NewBalance(chart []ledger.Account, start, end map[string]int64) Balance {
	assets := map[Line]*BalanceLine{}
	liabilities := map[Line]*BalanceLine{}
	var out Balance
	for _, a := range chart {
		s, e := start[a.ID], end[a.ID]
		if a.Type.ProfitAndLoss() {
			// Not closed into equity yet: the result is the equity's.
			out.UnclosedResultStartMinor -= s
			out.UnclosedResultEndMinor -= e
			continue
		}
		if s == 0 && e == 0 {
			continue
		}
		key, viaType := LineOf(a)
		lines, sign := assets, int64(1)
		if !isAsset(key) {
			lines, sign = liabilities, -1
		}
		l := lines[key]
		if l == nil {
			l = &BalanceLine{Key: key}
			lines[key] = l
		}
		l.StartMinor += sign * s
		l.EndMinor += sign * e
		l.Accounts = append(l.Accounts, BalanceAccount{AccountID: a.ID, Code: a.Code, Name: a.Name, ByType: viaType, StartMinor: sign * s, EndMinor: sign * e})
	}
	if out.UnclosedResultStartMinor != 0 || out.UnclosedResultEndMinor != 0 {
		l := liabilities[Equity]
		if l == nil {
			l = &BalanceLine{Key: Equity}
			liabilities[Equity] = l
		}
		l.StartMinor += out.UnclosedResultStartMinor
		l.EndMinor += out.UnclosedResultEndMinor
	}
	for _, k := range assetLines {
		if l := assets[k]; l != nil {
			out.Assets = append(out.Assets, *l)
			out.AssetsStartMinor += l.StartMinor
			out.AssetsEndMinor += l.EndMinor
		}
	}
	for _, k := range liabilityLines {
		if l := liabilities[k]; l != nil {
			out.Liabilities = append(out.Liabilities, *l)
			out.LiabilitiesStartMinor += l.StartMinor
			out.LiabilitiesEndMinor += l.EndMinor
		}
	}
	return out
}

func isAsset(l Line) bool {
	for _, x := range assetLines {
		if x == l {
			return true
		}
	}
	return false
}

// ResultAccount is an account in a profit-and-loss line.
type ResultAccount struct {
	AccountID string
	Code      string
	Name      string
	ByType    bool
	Minor     int64
}

// ResultLine is a line of the return's profit and loss: income credit
// positive, costs debit positive.
type ResultLine struct {
	Key      Line
	Minor    int64
	Accounts []ResultAccount
}

// Results is the business's profit and loss over a year.
type Results struct {
	Income      []ResultLine
	Costs       []ResultLine
	ResultMinor int64
}

// NewResults lays the year's movements (debit positive, the closing
// entry left out) of the chart's profit-and-loss accounts out in the
// return's lines.
func NewResults(chart []ledger.Account, moves map[string]int64) Results {
	lines := map[Line]*ResultLine{}
	var out Results
	for _, a := range chart {
		m := moves[a.ID]
		if !a.Type.ProfitAndLoss() || m == 0 {
			continue
		}
		key, viaType := LineOf(a)
		sign := int64(1)
		if isIncome(key) {
			sign = -1
		}
		l := lines[key]
		if l == nil {
			l = &ResultLine{Key: key}
			lines[key] = l
		}
		l.Minor += sign * m
		l.Accounts = append(l.Accounts, ResultAccount{AccountID: a.ID, Code: a.Code, Name: a.Name, ByType: viaType, Minor: sign * m})
		out.ResultMinor -= m
	}
	for _, k := range incomeLines {
		if l := lines[k]; l != nil {
			out.Income = append(out.Income, *l)
		}
	}
	for _, k := range costLines {
		if l := lines[k]; l != nil {
			out.Costs = append(out.Costs, *l)
		}
	}
	return out
}

func isIncome(l Line) bool {
	for _, x := range incomeLines {
		if x == l {
			return true
		}
	}
	return false
}
