package banking

import "github.com/adirkuhn/commerceos/domain/errs"

var (
	ErrPayoutNotIncoming     = errs.New("BANK_PAYOUT_NOT_INCOMING", "a payout is money coming in from a payment provider")
	ErrPayoutFee             = errs.New("BANK_PAYOUT_FEE", "the fee kept is zero or more")
	ErrPayoutFeeAccount      = errs.New("BANK_PAYOUT_FEE_ACCOUNT_MISSING", "the chart has no account for payment fees; pick one in Settings > Bookkeeping")
	ErrPayoutAlreadyBooked   = errs.New("BANK_PAYOUT_ALREADY_BOOKED", "this payout is already booked; undo its match first")
	ErrPayoutProviderMissing = errs.New("BANK_PAYOUT_PROVIDER_ACCOUNT", "choose the payment provider account the payout comes from")
	ErrPayoutFeePart         = errs.New("BANK_PAYOUT_FEE_PART", "this fee belongs to a payout; undo the payout's match instead")
	// ErrPayoutAmbiguous: more than one payout read from the provider's
	// reports fits the bank row; the wrapped text names them.
	ErrPayoutAmbiguous = errs.NewWithCause("BANK_PAYOUT_AMBIGUOUS", "more than one payout from the provider's reports fits this row")
)

// FeeDetail says where a payout's fee comes from.
type FeeDetail string

const (
	// FeeEstimated is the orders paid through the provider since its last
	// payout less what it paid out: what it likely kept.
	FeeEstimated FeeDetail = "estimated"
	// FeeTyped is the fee the user typed in from the provider's statement.
	FeeTyped FeeDetail = "typed"
	// FeeUnknown: no orders explain the payout, so only the net amount is
	// booked.
	FeeUnknown FeeDetail = "unknown"
	// FeeReport is the fee the provider's payout report gave, booked when
	// the report was read.
	FeeReport FeeDetail = "report"
)

// PayoutSplit is a payout as gross sales, the fee the provider kept and
// the net amount paid to the bank: Gross = Fee + Net.
type PayoutSplit struct {
	GrossMinor int64
	FeeMinor   int64
	NetMinor   int64
	Detail     FeeDetail
}

// SplitPayout splits a payout of net (the bank transaction's amount)
// given the gross of the orders it covers. A typed fee wins over the
// estimate; with no orders, or orders that do not exceed the payout, there
// is no fee detail and the payout stays net.
func SplitPayout(ordersGross int64, orders int, net int64, typedFee *int64) (PayoutSplit, error) {
	if net <= 0 {
		return PayoutSplit{}, ErrPayoutNotIncoming
	}
	if typedFee != nil {
		if *typedFee < 0 {
			return PayoutSplit{}, ErrPayoutFee
		}
		return PayoutSplit{GrossMinor: net + *typedFee, FeeMinor: *typedFee, NetMinor: net, Detail: FeeTyped}, nil
	}
	if orders == 0 || ordersGross <= net {
		return PayoutSplit{GrossMinor: net, NetMinor: net, Detail: FeeUnknown}, nil
	}
	return PayoutSplit{GrossMinor: ordersGross, FeeMinor: ordersGross - net, NetMinor: net, Detail: FeeEstimated}, nil
}
