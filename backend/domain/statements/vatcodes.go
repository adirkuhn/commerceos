package statements

import (
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
)

// VATMovement is the sum of one VAT code's journal lines on one side
// (turnover or cost, VAT owed, VAT to reclaim), debit positive.
type VATMovement struct {
	CodeID      string
	Side        vatreturn.Side
	AmountMinor int64
}

// VATCodeRow is one VAT code over a period: the turnover or costs it was
// charged on (Base), the VAT owed and the VAT to reclaim. Sales and
// journal codes count credits as turnover, purchase codes debits as
// costs, so both show positive; VAT owed shows credits, VAT to reclaim
// debits.
type VATCodeRow struct {
	Code    vat.Code
	Base    int64
	Owed    int64
	Reclaim int64
}

// VATByCode lists the codes with an amount in the period, in the shop's
// order of codes.
type VATByCode struct {
	Range   Range
	Rows    []VATCodeRow
	Owed    int64
	Reclaim int64
}

// NewVATByCode adds the movements up per code.
func NewVATByCode(r Range, codes []vat.Code, moves []VATMovement) VATByCode {
	rows := map[string]*VATCodeRow{}
	for _, c := range codes {
		rows[c.ID] = &VATCodeRow{Code: c}
	}
	out := VATByCode{Range: r}
	for _, m := range moves {
		row, ok := rows[m.CodeID]
		if !ok {
			continue
		}
		switch m.Side {
		case vatreturn.Payable:
			row.Owed -= m.AmountMinor
			out.Owed -= m.AmountMinor
		case vatreturn.Input:
			row.Reclaim += m.AmountMinor
			out.Reclaim += m.AmountMinor
		default:
			if row.Code.Kind == vat.Purchase {
				row.Base += m.AmountMinor
			} else {
				row.Base -= m.AmountMinor
			}
		}
	}
	for _, c := range codes {
		if row := rows[c.ID]; row.Base != 0 || row.Owed != 0 || row.Reclaim != 0 {
			out.Rows = append(out.Rows, *row)
		}
	}
	return out
}

// ReturnRows are the movements of the shop's own (non-OSS) codes as the
// VAT return counts them, so the report ties to the return's boxes.
func ReturnRows(codes []vat.Code, moves []VATMovement) []vatreturn.Row {
	byID := map[string]vat.Code{}
	for _, c := range codes {
		byID[c.ID] = c
	}
	var out []vatreturn.Row
	for _, m := range moves {
		c, ok := byID[m.CodeID]
		if !ok || c.Country != "" {
			continue
		}
		out = append(out, vatreturn.Row{Boxes: c.Boxes, Kind: c.Kind, Side: m.Side, AmountMinor: m.AmountMinor})
	}
	return out
}
