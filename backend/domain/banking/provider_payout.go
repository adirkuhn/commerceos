package banking

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/errs"
)

// A payment provider account (Stripe, Revolut merchant) holds what
// customers paid through the provider until the provider pays it out to
// the bank. The provider's payout report says, per payout, which
// payments, refunds, chargebacks and fees the payout settles. Read into
// the provider account, each payout is kept with its movements.

var (
	ErrProviderPayoutNotFound = errs.New("BANK_PROVIDER_PAYOUT_NOT_FOUND", "payout not found")
	ErrPayoutsNotProvider     = errs.New("BANK_PAYOUTS_NOT_PROVIDER", "a payout report is read into a payment provider account")
	ErrPayoutsNeedMapping     = errs.New("BANK_PAYOUTS_NEED_MAPPING", "this CSV is not a known payout report; map its columns, with the payout column, first")
	ErrPayoutsEmpty           = errs.New("BANK_PAYOUTS_EMPTY", "the file holds no payouts")
	ErrPayoutsIncomplete      = errs.New("BANK_PAYOUTS_INCOMPLETE", "the file holds no whole payout: export it from before the first payout you need")
	ErrPayoutsUnreadable      = errs.New("BANK_PAYOUTS_UNREADABLE", "the file is not a payout report this can read (Stripe's itemized payout reconciliation report or a mapped CSV)")
	ErrIsPayoutReport         = errs.New("BANK_IMPORT_IS_PAYOUT_REPORT", "this is a payout report; import it under Payouts on the payment provider's account")
)

// FormatPayoutsCSV names a provider's payout CSV read with the shop's
// mapping.
const FormatPayoutsCSV = "payouts_csv"

// ProviderPayout is one payout of a payment provider account with the
// movements it settles.
type ProviderPayout struct {
	ID        string
	TenantID  string
	AccountID string
	// ImportID is the reading that brought it.
	ImportID *string
	// ExternalID is the provider's own id of the payout.
	ExternalID string
	// PaidOn is the day the payout left the provider's balance.
	PaidOn time.Time
	// BankTransactionID is the bank row that received the net payout;
	// FeeTransactionID the row on the provider account that books the
	// fees it kept. nil until booked.
	BankTransactionID *string
	FeeTransactionID  *string
	Lines             []PayoutLine
	CreatedAt         time.Time
}

// PayoutLine is one movement a payout settles: GrossMinor is what it did
// to the provider balance before fees, FeeMinor what the provider kept on
// it.
type PayoutLine struct {
	ID         string
	PayoutID   string
	ExternalID string
	Kind       bankfile.PayoutKind
	OccurredOn time.Time
	GrossMinor int64
	FeeMinor   int64
	PaymentRef string
	ChargeRef  string
	// Description is the provider's text for the movement.
	Description string
	// InvoicePaymentID is the shop's payment the movement was matched
	// with; TransactionID the row on the provider account made for a
	// movement no payment books. nil when neither.
	InvoicePaymentID *string
	TransactionID    *string
	// InvoiceID and InvoiceNumber are the invoice the linked payment
	// pays, read with the line; empty when it has none.
	InvoiceID     string
	InvoiceNumber string
}

// NetMinor is what the movement adds to the payout.
func (l PayoutLine) NetMinor() int64 { return l.GrossMinor - l.FeeMinor }

// PayoutTotals sum a payout's movements: the payments it collected
// (Charges), the refunds and chargebacks (negative), other movements, the
// fees the provider kept (positive) and the net paid out:
// Charges + Refunds + Disputes + Other - Fees = Net.
type PayoutTotals struct {
	ChargesMinor  int64
	RefundsMinor  int64
	DisputesMinor int64
	OtherMinor    int64
	FeesMinor     int64
	NetMinor      int64
	Lines         int
}

// Add counts one movement in.
func (t *PayoutTotals) Add(l PayoutLine) {
	t.Lines++
	t.NetMinor += l.NetMinor()
	t.FeesMinor += l.FeeMinor
	switch l.Kind {
	case bankfile.PayoutCharge:
		t.ChargesMinor += l.GrossMinor
	case bankfile.PayoutRefund:
		t.RefundsMinor += l.GrossMinor
	case bankfile.PayoutDispute:
		t.DisputesMinor += l.GrossMinor
	case bankfile.PayoutFee:
		// A fee charged on its own takes its gross off the balance.
		t.FeesMinor -= l.GrossMinor
	default:
		t.OtherMinor += l.GrossMinor
	}
}

// Totals sums the payout's movements.
func (p ProviderPayout) Totals() PayoutTotals {
	var t PayoutTotals
	for _, l := range p.Lines {
		t.Add(l)
	}
	return t
}

// PayoutSummary is a payout without its movements, with their totals.
type PayoutSummary struct {
	ProviderPayout
	Totals PayoutTotals
}

// SkippedPayout is a payout of a report left out: its movements are in
// another currency than the account's, or the report holds only part of
// them (Incomplete).
type SkippedPayout struct {
	ExternalID string
	Currency   string
	Reason     SkipReason
}

// SkipReason is why a payout of a report was left out.
type SkipReason string

const (
	SkipOtherCurrency SkipReason = "currency"
	// SkipIncomplete: the report starts in the middle of the payout; a
	// report starting earlier reads it whole.
	SkipIncomplete SkipReason = "incomplete"
)

// PayoutsFromFile turns a payout report's payouts into the provider
// account's: those in the account's currency (a report that names none
// is taken to be). A payout with a movement in another currency is
// skipped and returned as such; a report with only those is refused.
func PayoutsFromFile(a Account, in []bankfile.Payout, now time.Time) ([]ProviderPayout, []SkippedPayout, error) {
	if a.Kind != KindPaymentProvider {
		return nil, nil, ErrPayoutsNotProvider
	}
	if !a.Active {
		return nil, nil, ErrInactive
	}
	out := make([]ProviderPayout, 0, len(in))
	var skipped []SkippedPayout
	for _, p := range in {
		if len(p.Lines) == 0 {
			continue
		}
		if other := otherCurrency(a.Currency, p); other != "" {
			skipped = append(skipped, SkippedPayout{ExternalID: clipTo(p.ID, 200), Currency: other, Reason: SkipOtherCurrency})
			continue
		}
		if p.Incomplete {
			skipped = append(skipped, SkippedPayout{ExternalID: clipTo(p.ID, 200), Currency: p.Currency, Reason: SkipIncomplete})
			continue
		}
		pp := ProviderPayout{TenantID: a.TenantID, AccountID: a.ID, ExternalID: clipTo(p.ID, 200), PaidOn: dateOf(p.Date), CreatedAt: now}
		for _, l := range p.Lines {
			pp.Lines = append(pp.Lines, PayoutLine{ExternalID: clipTo(l.ID, 200), Kind: l.Kind, OccurredOn: dateOf(l.Date),
				GrossMinor: l.Gross, FeeMinor: l.Fee, PaymentRef: clipTo(l.PaymentRef, 200), ChargeRef: clipTo(l.ChargeRef, 200),
				Description: clip(strings.Join(strings.Fields(l.Description), " "))})
		}
		out = append(out, pp)
	}
	switch {
	case len(out) == 0 && skippedFor(skipped, SkipOtherCurrency):
		return nil, nil, ErrCurrencyMismatch
	case len(out) == 0 && len(skipped) > 0:
		return nil, nil, ErrPayoutsIncomplete
	case len(out) == 0:
		return nil, nil, ErrPayoutsEmpty
	}
	return out, skipped, nil
}

func skippedFor(list []SkippedPayout, r SkipReason) bool {
	for _, s := range list {
		if s.Reason == r {
			return true
		}
	}
	return false
}

// otherCurrency is the currency of payout p, or of one of its movements,
// that is not ccy; "" when all are in ccy (or name none).
func otherCurrency(ccy string, p bankfile.Payout) string {
	if p.Currency != "" && p.Currency != ccy {
		return p.Currency
	}
	for _, l := range p.Lines {
		if l.Currency != "" && l.Currency != ccy {
			return l.Currency
		}
	}
	return ""
}

func clipTo(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// PayoutRepository keeps provider payouts. Every call runs in the caller's
// tenant transaction.
type PayoutRepository interface {
	// KnownPayouts maps those of externalIDs the account already has to
	// their payouts' ids.
	KnownPayouts(ctx context.Context, accountID string, externalIDs []string) (map[string]string, error)
	// AddPayouts stores payouts with their lines, setting their ids.
	AddPayouts(ctx context.Context, ps []ProviderPayout) error
	// ListPayouts is a page of the account's payouts, latest first, with
	// their totals, and how many it has.
	ListPayouts(ctx context.Context, accountID string, page, perPage int) ([]PayoutSummary, int, error)
	// GetPayout is a payout with its lines.
	GetPayout(ctx context.Context, id string) (*ProviderPayout, error)
	// PayoutsByIDs are payouts with their lines, in the order asked.
	PayoutsByIDs(ctx context.Context, ids []string) ([]ProviderPayout, error)
	// ImportPayouts are the ids of the payouts a reading brought.
	ImportPayouts(ctx context.Context, importID string) ([]string, error)
}

// PayoutFinder finds, for payouts of one account about to be stored,
// those the account already has: the same provider id.
type PayoutFinder struct{ Repo PayoutRepository }

var _ dedupe.Finder[ProviderPayout] = PayoutFinder{}

func (f PayoutFinder) FindExisting(ctx context.Context, in []ProviderPayout) ([]dedupe.Match, error) {
	if len(in) == 0 {
		return nil, nil
	}
	ids := make([]string, len(in))
	for i, p := range in {
		ids[i] = p.ExternalID
	}
	known, err := f.Repo.KnownPayouts(ctx, in[0].AccountID, ids)
	if err != nil {
		return nil, err
	}
	var out []dedupe.Match
	for i, p := range in {
		if id, ok := known[p.ExternalID]; ok {
			out = append(out, dedupe.Match{Index: i, ID: id})
		}
	}
	return out, nil
}
