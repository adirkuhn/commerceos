package posting

import (
	"math/big"
	"strings"

	"github.com/adirkuhn/commerceos/domain/journal"
)

// parity is a rate of exactly 1, in millionths (as domain/fx keeps rates).
const parity = 1_000_000

// ToShop turns an amount in another currency into the shop's currency at
// rateMicros (1 unit of the shop's currency in millionths of the other),
// rounded half away from zero to the cent.
func ToShop(amount, rateMicros int64) int64 {
	if amount == 0 || rateMicros <= 0 {
		return 0
	}
	n := new(big.Int).Mul(big.NewInt(amount), big.NewInt(parity))
	d := big.NewInt(rateMicros)
	q, r := new(big.Int).QuoRem(n, d, new(big.Int))
	// |r| * 2 >= d rounds away from zero
	if new(big.Int).Mul(new(big.Int).Abs(r), big.NewInt(2)).Cmp(d) >= 0 {
		if n.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return q.Int64()
}

// convertLines turns a document's lines, worked out in its own currency,
// into the shop's: each line converted on its own, and the receivable or
// payable line at anchor taking whatever keeps the entry balanced. Every
// line keeps its amount in the document's currency.
func convertLines(lines []journal.Line, anchor int, currency string, rateMicros int64) []journal.Line {
	var rest int64
	for i := range lines {
		lines[i].ForeignCurrency, lines[i].ForeignAmountMinor = currency, lines[i].AmountMinor
		if i == anchor {
			continue
		}
		lines[i].AmountMinor = ToShop(lines[i].AmountMinor, rateMicros)
		rest += lines[i].AmountMinor
	}
	lines[anchor].AmountMinor = -rest
	return lines
}

// Settlement is how payments clear a document in another currency: at the
// rate frozen on it, so that once paid in full exactly what was booked is
// cleared, whatever the rounding of each payment.
type Settlement struct {
	// RateMicros is the rate frozen on the document.
	RateMicros int64
	// Gross is the document's total in its own currency; Booked what its
	// entry put on debtors or creditors in the shop's (both positive for
	// an invoice or a purchase, negative for a credit note).
	Gross, Booked int64
	// Before is what was paid on the document before this payment, in its
	// own currency.
	Before int64
}

// at is how much of the receivable or payable paid reaches clears.
func (s Settlement) at(paid int64) int64 {
	if paid == s.Gross {
		return s.Booked
	}
	return ToShop(paid, s.RateMicros)
}

// Cleared is how much of the receivable or payable (in the shop's
// currency) a payment of amount (in the document's) clears.
func (s Settlement) Cleared(amount int64) int64 {
	return s.at(s.Before+amount) - s.at(s.Before)
}

// exchangeLine books a difference on the exchange result account; none
// when there is no difference.
func exchangeLine(amount int64, acc Accounts) ([]journal.Line, error) {
	if amount == 0 {
		return nil, nil
	}
	if acc.ExchangeResult == "" {
		return nil, ErrRoleMissing
	}
	return []journal.Line{{AccountID: acc.ExchangeResult, AmountMinor: amount}}, nil
}

// foreignPayment: the money is worth what the payment date's rate says;
// debtors or creditors are cleared at the rate the document was booked at;
// the difference is an exchange gain or loss.
func foreignPayment(p Payment, acc Accounts, account string, sign int64) (*Plan, error) {
	if p.RateMicros <= 0 || p.Settlement == nil {
		return nil, ErrExchangeRateMissing
	}
	currency := strings.ToUpper(p.Currency)
	money := ToShop(p.Amount, p.RateMicros)
	cleared := p.Settlement.Cleared(p.Amount)
	party := journal.Line{AccountID: account, AmountMinor: sign * cleared, ForeignCurrency: currency, ForeignAmountMinor: sign * p.Amount}
	suspense := journal.Line{AccountID: p.money(acc), AmountMinor: -sign * money, ForeignCurrency: currency, ForeignAmountMinor: -sign * p.Amount}
	if sign < 0 {
		party.CustomerID = p.PartyID
	} else {
		party.SupplierID = p.PartyID
	}
	diff, err := exchangeLine(sign*(money-cleared), acc)
	if err != nil {
		return nil, err
	}
	lines := []journal.Line{party, suspense}
	if sign < 0 {
		lines = []journal.Line{suspense, party}
	}
	return finish(p.PaidOn, p.Number, append(lines, diff...)), nil
}

// foreignTransaction is ForTransaction for an account in another currency:
// every part is worth what the booking date's rate says, except a match
// with a document, which clears it at the document's own rate and books
// the difference as an exchange gain or loss.
func foreignTransaction(t Transaction, acc Accounts) (*Plan, error) {
	if t.RateMicros <= 0 {
		return nil, ErrExchangeRateMissing
	}
	if t.LedgerAccountID == nil || *t.LedgerAccountID == "" {
		return nil, ErrAccountWithoutLedger
	}
	currency := strings.ToUpper(t.Currency)
	total := ToShop(t.Amount, t.RateMicros)
	lines := []journal.Line{{AccountID: *t.LedgerAccountID, AmountMinor: total, ForeignCurrency: currency, ForeignAmountMinor: t.Amount}}
	rest, restForeign := total, t.Amount
	for _, l := range t.Links {
		money := ToShop(l.Amount, t.RateMicros)
		line := journal.Line{AmountMinor: -money, ForeignCurrency: currency, ForeignAmountMinor: -l.Amount}
		var diff []journal.Line
		switch l.Kind {
		case LinkInvoice, LinkIncoming:
			if l.Kind == LinkInvoice {
				line.AccountID, line.CustomerID = acc.Debtors, l.PartyID
			} else {
				line.AccountID, line.SupplierID = acc.Creditors, l.PartyID
			}
			if l.Settlement != nil {
				// an invoice is paid by money in (+), a purchase by money out (-)
				paid := l.Amount
				if l.Kind == LinkIncoming {
					paid = -l.Amount
				}
				cleared := l.Settlement.Cleared(paid)
				if l.Kind == LinkInvoice {
					line.AmountMinor = -cleared
				} else {
					line.AmountMinor = cleared
				}
				var err error
				if diff, err = exchangeLine(-money-line.AmountMinor, acc); err != nil {
					return nil, err
				}
			}
		case LinkCategory:
			line.AccountID = l.LedgerAccountID
		case LinkTransfer:
			if l.LedgerAccountID == "" {
				return nil, ErrAccountWithoutLedger
			}
			line.AccountID = l.LedgerAccountID
		default:
			return nil, ErrUnknownSource
		}
		rest -= money
		restForeign -= l.Amount
		lines = append(lines, line)
		lines = append(lines, diff...)
	}
	if restForeign == 0 && rest != 0 && acc.ExchangeResult != "" {
		// all of it matched: the cent the parts round off is an exchange difference
		lines = append(lines, journal.Line{AccountID: acc.ExchangeResult, AmountMinor: -rest})
	} else {
		lines = append(lines, journal.Line{AccountID: acc.Suspense, AmountMinor: -rest, ForeignCurrency: currency, ForeignAmountMinor: -restForeign})
	}
	return finish(t.BookingDate, t.Description, lines), nil
}
