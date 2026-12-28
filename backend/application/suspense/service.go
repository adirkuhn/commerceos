// Package suspense holds the use cases of the "To classify" page: what
// waits on the suspense account, the payments that wait for their bank
// transaction with the one that clearly pays each, and booking such a
// payment on another account when no bank transaction will come.
package suspense

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/suspense"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ErrDirection: a list's direction is in, out or neither.
var ErrDirection = errs.New("SUSPENSE_DIRECTION", "the direction is in or out")

// Page bounds of the waiting payments.
const (
	perPageDefault = 20
	perPageMax     = 100
)

// Chart lists the shop's ledger accounts (ledger.Repository).
type Chart interface {
	List(ctx context.Context) ([]ledger.Account, error)
}

// Balances reads the trial balance (journal.Reader).
type Balances interface {
	TrialBalance(ctx context.Context, from, to, yearStart *time.Time) ([]journal.Balance, error)
}

// Locks reads where the books start (periods.Store).
type Locks interface {
	Lock(ctx context.Context) (periods.Lock, error)
}

// Suggester finds the bank transaction that clearly pays a document's
// waiting payment (banking's payment search); nil when none.
type Suggester interface {
	Best(ctx context.Context, kind suspense.PaymentKind, documentID string) (*banking.TransactionSuggestion, error)
}

// Booker books a waiting payment on another account through the
// document's own use case, which raises its event and reposts it.
type Booker interface {
	BookPaymentOn(ctx context.Context, kind suspense.PaymentKind, documentID, paymentID, accountID string) error
}

type Deps struct {
	DB        *gorm.DB
	Reader    suspense.Reader
	Chart     Chart
	Balances  Balances
	Locks     Locks
	Suggester Suggester
	Booker    Booker
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

func (s *Service) run(ctx context.Context, op string, fn func(ctx context.Context) error) error {
	if err := tenant.WithTenant(ctx, s.d.DB, fn); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}

// WaitingPayment is a waiting payment with the bank transaction that
// clearly pays it, if one stands out.
type WaitingPayment struct {
	Payment suspense.Payment
	Match   *banking.TransactionSuggestion
}

// Summary is the suspense account's balance and what explains it, from
// the day the books start.
func (s *Service) Summary(ctx context.Context) (suspense.Summary, error) {
	var out suspense.Summary
	err := s.run(ctx, "suspenseSummary", func(ctx context.Context) error {
		since, err := s.since(ctx)
		if err != nil {
			return err
		}
		account, balance, err := s.balance(ctx)
		if err != nil {
			return err
		}
		bank, err := s.d.Reader.BankTotals(ctx, since)
		if err != nil {
			return err
		}
		pay, err := s.d.Reader.PaymentTotals(ctx, since)
		if err != nil {
			return err
		}
		out = suspense.NewSummary(balance, bank, pay)
		out.AccountID = account
		return nil
	})
	return out, err
}

// WaitingPayments lists the payments waiting for their bank transaction
// from the day the books start, each with the transaction that clearly
// pays it. The search for each runs on its own, after the list is read.
func (s *Service) WaitingPayments(ctx context.Context, f suspense.Filter) ([]WaitingPayment, int, error) {
	if f.Direction != "" && f.Direction != "in" && f.Direction != "out" {
		return nil, 0, ErrDirection
	}
	f.Page = max(f.Page, 1)
	if f.PerPage <= 0 {
		f.PerPage = perPageDefault
	}
	f.PerPage = min(f.PerPage, perPageMax)
	var list []suspense.Payment
	var total int
	err := s.run(ctx, "listWaitingPayments", func(ctx context.Context) error {
		var err error
		if f.Since, err = s.since(ctx); err != nil {
			return err
		}
		list, total, err = s.d.Reader.WaitingPayments(ctx, f)
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]WaitingPayment, len(list))
	for i, p := range list {
		out[i].Payment = p
		best, err := s.d.Suggester.Best(ctx, p.Kind, p.DocumentID)
		if err != nil {
			return nil, 0, fmt.Errorf("listWaitingPayments: suggest: %w", err)
		}
		if best != nil && best.Best {
			out[i].Match = best
		}
	}
	return out, total, nil
}

// BookElsewhere books a waiting payment on accountID: no bank transaction
// will come (paid privately, from a loan, written off). The account must
// take such a payment (ledger.TakesPaymentElsewhere).
func (s *Service) BookElsewhere(ctx context.Context, kind suspense.PaymentKind, paymentID, accountID string) error {
	if !kind.Valid() {
		return suspense.ErrPaymentKind
	}
	var p suspense.Payment
	err := s.run(ctx, "bookPaymentElsewhere", func(ctx context.Context) error {
		var err error
		if p, err = s.d.Reader.WaitingPayment(ctx, kind, paymentID); err != nil {
			return err
		}
		accounts, err := s.d.Chart.List(ctx)
		if err != nil {
			return err
		}
		for _, a := range accounts {
			if a.ID == accountID && ledger.TakesPaymentElsewhere(a) {
				return nil
			}
		}
		return suspense.ErrAccountNotForPayment
	})
	if err != nil {
		return err
	}
	if err := s.d.Booker.BookPaymentOn(ctx, kind, p.DocumentID, p.ID, accountID); err != nil {
		return fmt.Errorf("bookPaymentElsewhere: %w", err)
	}
	return nil
}

// since is the day the books start, nil when they have no start.
func (s *Service) since(ctx context.Context) (*time.Time, error) {
	l, err := s.d.Locks.Lock(ctx)
	if err != nil {
		return nil, err
	}
	return l.BooksFrom, nil
}

// balance is the suspense account and its balance, debit positive; ""
// and 0 when the chart has none.
func (s *Service) balance(ctx context.Context) (string, int64, error) {
	accounts, err := s.d.Chart.List(ctx)
	if err != nil {
		return "", 0, err
	}
	holder := ledger.Holder(accounts, ledger.RoleSuspense)
	if holder == nil {
		return "", 0, nil
	}
	tb, err := s.d.Balances.TrialBalance(ctx, nil, nil, nil)
	if err != nil {
		return "", 0, err
	}
	for _, b := range tb {
		if b.AccountID == holder.ID {
			return holder.ID, b.OpeningMinor + b.DebitMinor - b.CreditMinor, nil
		}
	}
	return holder.ID, 0, nil
}
