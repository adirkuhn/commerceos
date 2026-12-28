package suspense

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/suspense"
)

type searcher struct {
	in  appbanking.PaymentSearchInput
	out *appbanking.PaymentSearch
	err error
}

func (s *searcher) SearchPayments(_ context.Context, in appbanking.PaymentSearchInput) (*appbanking.PaymentSearch, error) {
	s.in = in
	return s.out, s.err
}

func TestSuggester_takes_the_searchs_first_suggestion(t *testing.T) {
	first := banking.TransactionSuggestion{Score: 9, Best: true}
	s := &searcher{out: &appbanking.PaymentSearch{Suggestions: []banking.TransactionSuggestion{first, {Score: 2}}}}

	got, err := suggester{s}.Best(context.Background(), suspense.IncomingPayment, "doc-1")

	require.NoError(t, err)
	assert.Equal(t, &first, got)
	assert.Equal(t, appbanking.PaymentSearchInput{IncomingID: "doc-1", Page: 1, PerPage: 1}, s.in)
}

func TestSuggester_none(t *testing.T) {
	s := &searcher{out: &appbanking.PaymentSearch{}}
	got, err := suggester{s}.Best(context.Background(), suspense.InvoicePayment, "inv-1")
	require.NoError(t, err)
	assert.Nil(t, got)
	assert.Equal(t, "inv-1", s.in.InvoiceID)

	// A document that takes no payment any more has nothing to suggest.
	s = &searcher{err: banking.ErrTargetNotOpen}
	got, err = suggester{s}.Best(context.Background(), suspense.InvoicePayment, "inv-1")
	require.NoError(t, err)
	assert.Nil(t, got)

	s = &searcher{err: errors.New("db down")}
	_, err = suggester{s}.Best(context.Background(), suspense.InvoicePayment, "inv-1")
	assert.ErrorContains(t, err, "db down")
}

type paymentBooker struct{ got string }

func (b *paymentBooker) BookPaymentOn(_ context.Context, doc, payment, account string) error {
	b.got = doc + ":" + payment + ">" + account
	return nil
}

func TestBooker_books_through_the_documents_own_use_case(t *testing.T) {
	inv, inc := &paymentBooker{}, &paymentBooker{}
	b := booker{invoices: inv, incoming: inc}

	require.NoError(t, b.BookPaymentOn(context.Background(), suspense.InvoicePayment, "inv-1", "p1", "acc"))
	require.NoError(t, b.BookPaymentOn(context.Background(), suspense.IncomingPayment, "doc-1", "p2", "acc"))

	assert.Equal(t, "inv-1:p1>acc", inv.got)
	assert.Equal(t, "doc-1:p2>acc", inc.got)
	assert.ErrorIs(t, b.BookPaymentOn(context.Background(), "order", "x", "p", "acc"), suspense.ErrPaymentKind)
}
