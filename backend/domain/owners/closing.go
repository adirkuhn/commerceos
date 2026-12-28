package owners

import "github.com/adirkuhn/commerceos/domain/journal"

// ClosingLines are the lines a partnership adds to a year's closing
// entry: the result, now on the result account, moved to each partner's
// capital by their allocation, and each partner's private deposits and
// withdrawals (their balances in private, debit positive) closed into
// their capital. Every pair of lines balances; none when nothing moves.
func ClosingLines(resultAccountID string, partners []Partner, alloc []Allocation, private map[string]int64) []journal.Line {
	byID := make(map[string]Partner, len(partners))
	for _, p := range partners {
		byID[p.ID] = p
	}
	var total int64
	for _, a := range alloc {
		total += a.TotalMinor
	}
	var lines []journal.Line
	if total != 0 {
		lines = append(lines, journal.Line{AccountID: resultAccountID, AmountMinor: total, Description: "Profit split"})
	}
	for _, a := range alloc {
		p := byID[a.PartnerID]
		if a.TotalMinor != 0 {
			lines = append(lines, journal.Line{AccountID: p.CapitalAccountID, AmountMinor: -a.TotalMinor, Description: "Profit share " + p.Name})
		}
		lines = appendToCapital(lines, p, p.DepositsAccountID, private, "Private deposits "+p.Name+" to capital")
		lines = appendToCapital(lines, p, p.WithdrawalsAccountID, private, "Private withdrawals "+p.Name+" to capital")
	}
	return lines
}

func appendToCapital(lines []journal.Line, p Partner, account string, private map[string]int64, text string) []journal.Line {
	b := private[account]
	if account == "" || b == 0 {
		return lines
	}
	return append(lines,
		journal.Line{AccountID: account, AmountMinor: -b, Description: text},
		journal.Line{AccountID: p.CapitalAccountID, AmountMinor: b, Description: text})
}
