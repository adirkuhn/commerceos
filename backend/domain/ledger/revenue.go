package ledger

import "github.com/adirkuhn/commerceos/domain/vat"

// revenueByBox is the RGS account (by RGS code) that takes the turnover
// of goods reported in each box of the Dutch VAT return.
var revenueByBox = map[string]string{
	"1a": "WOmzNohOlh", // 8002010 high rate
	"1b": "WOmzNohOlv", // 8002020 low rate
	"1c": "WOmzNohOlo", // 8002030 other rates, not 0%
	"1e": "WOmzNohOlg", // 8002060 0% or not taxed here
	"2a": "WOmzNohOll", // 8002070 reverse-charged
	"3a": "WOmzNohOln", // 8002080 export outside the EU
	"3b": "WOmzNohOli", // 8002090 supplies within the EU
	"3c": "WOmzNohOla", // 8002100 distance sales within the EU
}

// PlanRevenueAccounts picks a revenue account for each sales code that has
// none yet: the chart's RGS account for the code's turnover box, unless
// archived. Codes
// whose box has no such account in the chart are left out; they keep
// booking on the sales account. It returns account ids by code id.
func PlanRevenueAccounts(chart []Account, codes []vat.Code) map[string]string {
	byTaxonomy := map[string]string{}
	for _, a := range chart {
		if a.Taxonomy != "" && a.Type == Revenue && !a.Archived() {
			if _, ok := byTaxonomy[a.Taxonomy]; !ok {
				byTaxonomy[a.Taxonomy] = a.ID
			}
		}
	}
	out := map[string]string{}
	for _, c := range codes {
		if c.RevenueAccountID != nil {
			continue
		}
		if id, ok := byTaxonomy[revenueByBox[c.TurnoverBox()]]; ok {
			out[c.ID] = id
		}
	}
	return out
}
