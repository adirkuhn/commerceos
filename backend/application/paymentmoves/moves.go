// Package paymentmoves moves booked invoice payments to another money
// account in bulk (#325): when an import or an old payment method setting
// put them on the wrong one, one provider account shows too much and the
// other too little. A payment's journal entry is reversed and posted again
// on the new account (posting follows invoices.payment.account_changed);
// amounts, invoices, revenue and VAT do not change.
package paymentmoves

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Accounts finds a money account with its balance.
type Accounts interface {
	GetAccount(ctx context.Context, id string) (*banking.Summary, error)
}

// Locks is the books' lock: filed VAT periods and closed years.
type Locks interface {
	Lock(ctx context.Context) (periods.Lock, error)
}

type Service struct {
	db       *gorm.DB
	accounts Accounts
	moves    invoices.PaymentMoves
	locks    Locks
	outbox   eventrecord.Enqueuer
}

func NewService(db *gorm.DB, accounts Accounts, moves invoices.PaymentMoves, locks Locks, outbox eventrecord.Enqueuer) *Service {
	return &Service{db: db, accounts: accounts, moves: moves, locks: locks, outbox: outbox}
}

// Account is one side of a move: its balance now and after it.
type Account struct {
	ID, Name, Currency       string
	BalanceMinor, AfterMinor int64
}

// PaymentCheck is a payment as the preview sees it. BooksOn is the day its
// entries go in the books: its paid day, or the first open day when that is
// in a filed VAT period or closed year (Locked). Err says why it stays
// (invoices.ErrPaymentInPayout).
type PaymentCheck struct {
	invoices.BookedPayment
	BooksOn time.Time
	Locked  bool
	Err     error
}

// Preview is what a move would do.
type Preview struct {
	From, To Account
	Payments []PaymentCheck
	// Count and TotalMinor are the payments that would move.
	Count      int
	TotalMinor int64
	More       bool
}

// Outcome is one payment's move.
type Outcome struct {
	PaymentID string
	Err       error
}

// Preview lists the payments booked on fromID that the filter takes and
// what moving them to toID does to both balances, writing nothing.
func (s *Service) Preview(ctx context.Context, fromID, toID string, f invoices.PaymentMoveFilter) (Preview, error) {
	if err := f.Validate(); err != nil {
		return Preview{}, fmt.Errorf("previewPaymentMoves: %w", err)
	}
	var out Preview
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		from, to, err := s.pair(ctx, fromID, toID)
		if err != nil {
			return err
		}
		lock, err := s.locks.Lock(ctx)
		if err != nil {
			return err
		}
		f.Currency = from.Currency
		payments, more, err := s.moves.BookedOn(ctx, *from.LedgerAccountID, f, invoices.MaxPaymentMoves)
		if err != nil {
			return err
		}
		out.More = more
		for _, p := range payments {
			c := PaymentCheck{BookedPayment: p, BooksOn: lock.Open(p.PaidOn), Locked: lock.Locked(p.PaidOn)}
			if p.InPayout {
				c.Err = invoices.ErrPaymentInPayout
			} else {
				out.Count++
				out.TotalMinor += p.AmountMinor
			}
			out.Payments = append(out.Payments, c)
		}
		out.From = Account{ID: from.ID, Name: from.Name, Currency: from.Currency, BalanceMinor: from.BalanceMinor, AfterMinor: from.BalanceMinor - out.TotalMinor}
		out.To = Account{ID: to.ID, Name: to.Name, Currency: to.Currency, BalanceMinor: to.BalanceMinor, AfterMinor: to.BalanceMinor + out.TotalMinor}
		return nil
	})
	if err != nil {
		return Preview{}, fmt.Errorf("previewPaymentMoves: %w", err)
	}
	return out, nil
}

// Move moves each payment from fromID to toID on its own: one booked on
// fromID and in no payout is moved, any other is told why and the rest go
// on. Run again, nothing moves twice.
func (s *Service) Move(ctx context.Context, fromID, toID string, paymentIDs []string) ([]Outcome, error) {
	switch {
	case len(paymentIDs) == 0:
		return nil, fmt.Errorf("movePayments: %w", invoices.ErrPaymentMoveEmpty)
	case len(paymentIDs) > invoices.MaxPaymentMoves:
		return nil, fmt.Errorf("movePayments: %w", invoices.ErrPaymentMoveTooMany)
	}
	var from, to *banking.Summary
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		from, to, err = s.pair(ctx, fromID, toID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("movePayments: %w", err)
	}
	out := make([]Outcome, 0, len(paymentIDs))
	for _, id := range paymentIDs {
		err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error { return s.move(ctx, id, *from, *to) })
		if ctx.Err() != nil {
			return out, fmt.Errorf("movePayments: %w", ctx.Err())
		}
		out = append(out, Outcome{PaymentID: id, Err: err})
	}
	return out, nil
}

func (s *Service) move(ctx context.Context, paymentID string, from, to banking.Summary) error {
	invoiceID, moved, err := s.moves.Move(ctx, paymentID, *from.LedgerAccountID, *to.LedgerAccountID)
	if err != nil {
		return err
	}
	if !moved {
		inPayout, err := s.moves.InPayout(ctx, paymentID)
		if err != nil {
			return err
		}
		if inPayout {
			return invoices.ErrPaymentInPayout
		}
		return invoices.ErrPaymentNotOnAccount
	}
	return eventrecord.Record(ctx, s.outbox, events.InvoicePaymentAccountChanged, paymentID,
		eventrecord.Data{"invoice_id": invoiceID, "from_account_id": from.ID, "to_account_id": to.ID},
		eventrecord.NewChanges().Set("ledger_account_id", *from.LedgerAccountID, *to.LedgerAccountID))
}

// pair is the two accounts, checked: different, both in the books, one
// currency.
func (s *Service) pair(ctx context.Context, fromID, toID string) (*banking.Summary, *banking.Summary, error) {
	if fromID == "" || fromID == toID {
		return nil, nil, invoices.ErrPaymentMoveAccounts
	}
	from, err := s.accounts.GetAccount(ctx, fromID)
	if err != nil {
		return nil, nil, err
	}
	to, err := s.accounts.GetAccount(ctx, toID)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case from.LedgerAccountID == nil || to.LedgerAccountID == nil:
		return nil, nil, invoices.ErrPaymentMoveNoLedger
	case *from.LedgerAccountID == *to.LedgerAccountID:
		return nil, nil, invoices.ErrPaymentMoveAccounts
	case from.Currency != to.Currency:
		return nil, nil, invoices.ErrPaymentMoveCurrency
	}
	return from, to, nil
}
