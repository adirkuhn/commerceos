package banking

import (
	"context"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
)

// PayoutInput books a payout: the provider account it comes from, and
// the fee the provider kept when the user read it off the provider's
// statement (nil: estimated from the orders it covers).
type PayoutInput struct {
	ProviderAccountID string
	FeeMinor          *int64
}

// PayoutResult is a booked payout: how it splits, and the bank
// transaction's matches.
type PayoutResult struct {
	Split   banking.PayoutSplit
	Matches *Matches
}

// payoutOrders is what a payout from provider into t covers.
func (s *Service) payoutOrders(ctx context.Context, t *banking.Transaction, providerAccountID string) (*Payout, *banking.Summary, error) {
	if providerAccountID == "" {
		return nil, nil, banking.ErrPayoutProviderMissing
	}
	p, err := s.repo.GetAccount(ctx, providerAccountID)
	if err != nil {
		return nil, nil, err
	}
	if p.Kind != banking.KindPaymentProvider {
		return nil, nil, banking.ErrInvalidProvider
	}
	from, err := s.match.LastPayoutBefore(ctx, p.ID, t.ID, t.BookingDate)
	if err != nil {
		return nil, nil, err
	}
	orders, err := s.match.ProviderOrders(ctx, p.Account, from, t.BookingDate)
	if err != nil {
		return nil, nil, err
	}
	out := &Payout{From: from, To: t.BookingDate, Orders: orders}
	for _, o := range orders {
		out.GrossMinor += o.TotalMinor
	}
	return out, p, nil
}

// BookPayout books a bank transaction as a payout from a payment
// provider, split into gross, fee and net: the net moves from the
// provider account, and the fee the provider kept is booked on the
// provider account against the payment fees account. Without a fee
// (no orders explain the payout) only the net is booked.
func (s *Service) BookPayout(ctx context.Context, transactionID string, in PayoutInput) (*PayoutResult, error) {
	var out *PayoutResult
	err := s.run(ctx, "bookBankPayout", func(ctx context.Context) error {
		t, err := s.match.LockTransaction(ctx, transactionID)
		if err != nil {
			return err
		}
		if t.AmountMinor <= 0 {
			return banking.ErrPayoutNotIncoming
		}
		if t.LinkedMinor != 0 {
			return banking.ErrPayoutAlreadyBooked
		}
		po, provider, err := s.payoutOrders(ctx, t, in.ProviderAccountID)
		if err != nil {
			return err
		}
		split, err := banking.SplitPayout(po.GrossMinor, len(po.Orders), t.AmountMinor, in.FeeMinor)
		if err != nil {
			return err
		}
		feeAccount := ""
		if split.FeeMinor > 0 {
			if feeAccount, err = s.match.PaymentFeesAccount(ctx); err != nil {
				return err
			}
			if feeAccount == "" {
				return banking.ErrPayoutFeeAccount
			}
		}
		if err := s.allocate(ctx, *t, banking.AllocationInput{AmountMinor: t.AmountMinor, CounterAccountID: &provider.ID},
			banking.ViaManual, nil); err != nil {
			return err
		}
		if split.FeeMinor > 0 {
			if err := s.bookFee(ctx, *t, provider.Account, split.FeeMinor, feeAccount); err != nil {
				return err
			}
		}
		if err := eventrecord.Record(ctx, s.outbox, events.BankPayoutBooked, t.ID, eventrecord.Data{
			"provider_account_id": provider.ID, "gross_minor_units": split.GrossMinor, "fee_minor_units": split.FeeMinor,
			"net_minor_units": split.NetMinor, "fee_detail": string(split.Detail), "orders": len(po.Orders),
		}); err != nil {
			return err
		}
		m, err := s.matches(ctx, transactionID)
		if err != nil {
			return err
		}
		out = &PayoutResult{Split: split, Matches: m}
		return nil
	})
	return out, err
}

// bookFee books the fee a provider kept from payout t: a transaction on
// the provider account, on the payout's date, matched on the payment
// fees account. It is not checked against today: the payout already is.
func (s *Service) bookFee(ctx context.Context, t banking.Transaction, provider banking.Account, fee int64, feeAccount string) error {
	payout := t.ID
	created := s.now().UTC()
	f := &banking.Transaction{TenantID: t.TenantID, AccountID: provider.ID, BookingDate: t.BookingDate, AmountMinor: -fee,
		CounterpartyName: provider.Name, Description: "Fee kept from payout", Source: banking.SourceManual,
		PayoutOf: &payout, CreatedAt: created, UpdatedAt: created}
	if err := s.repo.CreateTransaction(ctx, f); err != nil {
		return err
	}
	if err := eventrecord.Record(ctx, s.outbox, events.BankTransactionCreated, f.ID, txData(f)); err != nil {
		return err
	}
	return s.allocate(ctx, *f, banking.AllocationInput{AmountMinor: -fee, LedgerAccountID: &feeAccount}, banking.ViaManual, nil)
}

// dropPayoutFee removes the fee booked with payout payoutID, if any:
// its matches, then the transaction.
func (s *Service) dropPayoutFee(ctx context.Context, payoutID string) error {
	f, err := s.match.PayoutFee(ctx, payoutID)
	if err != nil || f == nil {
		return err
	}
	allocs, err := s.match.Allocations(ctx, f.ID)
	if err != nil {
		return err
	}
	for _, a := range allocs {
		if err := s.match.DeleteAllocation(ctx, f.ID, a.ID); err != nil {
			return err
		}
	}
	if err := s.repo.DeleteTransaction(ctx, f.ID); err != nil {
		return err
	}
	return eventrecord.Record(ctx, s.outbox, events.BankTransactionDeleted, f.ID, eventrecord.Data{"account_id": f.AccountID})
}

