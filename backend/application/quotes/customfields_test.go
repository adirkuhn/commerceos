package quotes_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appquotes "github.com/adirkuhn/commerceos/application/quotes"
	"github.com/adirkuhn/commerceos/domain/customfields"
)

type requiredStub struct{ empty bool }

func (r *requiredStub) Check(_ context.Context, e customfields.Entity, _, _ string) error {
	if r.empty && e == customfields.Quote {
		return fmt.Errorf("%w: Region", customfields.ErrRequiredMissing)
	}
	return nil
}

func TestFinaliseQuote_waits_for_required_custom_fields(t *testing.T) {
	draft := saved()
	draft.Number = 0
	repo := newStubRepo(draft)
	req := &requiredStub{empty: true}
	uc := appquotes.NewFinaliseQuoteUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{}).WithCustomFields(req)

	_, err := uc.Execute(ctxFor(), "q-1")
	assert.ErrorIs(t, err, customfields.ErrRequiredMissing)
	assert.Empty(t, repo.updated, "stays a draft")

	req.empty = false
	q, err := appquotes.NewFinaliseQuoteUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{}).WithCustomFields(req).Execute(ctxFor(), "q-1")
	require.NoError(t, err)
	assert.NotZero(t, q.Number)
}
