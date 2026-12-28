package suspense

import (
	"context"
	"errors"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appsuspense "github.com/adirkuhn/commerceos/application/suspense"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/suspense"
	incominghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/incoming"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// Register mounts the To classify API on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer) {
	Mount(rg, NewHandler(NewService(db, outbox)))
}

// NewService wires the use cases: the suspense account from the chart and
// the journal, suggestions from the bank's payment search, booking
// through the invoices and incoming documents use cases.
func NewService(db *gorm.DB, outbox eventrecord.Enqueuer) *appsuspense.Service {
	return appsuspense.NewService(appsuspense.Deps{
		DB: db, Reader: repositories.NewSuspenseRepo(db), Chart: repositories.NewLedgerRepo(db),
		Balances: repositories.NewJournalRepo(db), Locks: repositories.NewPeriodsRepo(db),
		Suggester: suggester{paymentSearch(db, outbox)},
		Booker:    booker{invoices: invoicehandler.NewService(db, outbox), incoming: incominghandler.PaymentService(db, outbox)},
	})
}

// paymentSearch is the bank's payment search, as the bank API ranks it:
// the documents' matching, and the period lock for a match's booking day.
func paymentSearch(db *gorm.DB, outbox eventrecord.Enqueuer) *appbanking.Service {
	repo := repositories.NewBankingRepo(db)
	return appbanking.NewService(db, repo, outbox).
		WithShop(repositories.NewTenantSettingsRepo(db)).
		WithMatching(repo, repositories.NewInvoiceRepo(db), invoicehandler.NewService(db, outbox),
			repositories.NewIncomingDocumentRepo(db), incominghandler.PaymentService(db, outbox)).
		WithPeriodLocks(repositories.NewPeriodsRepo(db)).
		WithPaymentSearch(repo)
}

// paymentSearcher is banking's search for a document's payment.
type paymentSearcher interface {
	SearchPayments(ctx context.Context, in appbanking.PaymentSearchInput) (*appbanking.PaymentSearch, error)
}

// suggester is appsuspense.Suggester on banking's payment search: its
// first suggestion, ranked best first.
type suggester struct{ search paymentSearcher }

func (s suggester) Best(ctx context.Context, kind suspense.PaymentKind, documentID string) (*banking.TransactionSuggestion, error) {
	in := appbanking.PaymentSearchInput{Page: 1, PerPage: 1}
	if kind == suspense.IncomingPayment {
		in.IncomingID = documentID
	} else {
		in.InvoiceID = documentID
	}
	found, err := s.search.SearchPayments(ctx, in)
	if errors.Is(err, banking.ErrTargetNotOpen) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(found.Suggestions) == 0 {
		return nil, nil
	}
	best := found.Suggestions[0]
	return &best, nil
}

// paymentBooking is a document's use case booking its waiting payment on
// an account (invoices and incoming documents).
type paymentBooking interface {
	BookPaymentOn(ctx context.Context, documentID, paymentID, accountID string) error
}

// booker is appsuspense.Booker on the documents' own use cases.
type booker struct{ invoices, incoming paymentBooking }

func (b booker) BookPaymentOn(ctx context.Context, kind suspense.PaymentKind, documentID, paymentID, accountID string) error {
	switch kind {
	case suspense.InvoicePayment:
		return b.invoices.BookPaymentOn(ctx, documentID, paymentID, accountID)
	case suspense.IncomingPayment:
		return b.incoming.BookPaymentOn(ctx, documentID, paymentID, accountID)
	}
	return suspense.ErrPaymentKind
}
