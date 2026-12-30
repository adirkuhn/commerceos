package customers_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
)

// stubLanguages is the customers' language column; fromOrder marks the
// languages that came from an order (the rest were set by hand).
type stubLanguages struct {
	languages map[string]string
	fromOrder map[string]bool
	err       error
}

func (s *stubLanguages) SetLanguages(_ context.Context, ids []string, language string) ([]customersDomain.LanguageChange, error) {
	if s.err != nil {
		return nil, s.err
	}
	var out []customersDomain.LanguageChange
	for _, id := range ids {
		before, ok := s.languages[id]
		if !ok || before == language {
			continue
		}
		s.languages[id] = language
		out = append(out, customersDomain.LanguageChange{ID: id, Before: before})
	}
	return out, nil
}

func (s *stubLanguages) FollowOrderLanguage(_ context.Context, id, language string) (string, bool, error) {
	if s.err != nil {
		return "", false, s.err
	}
	before, ok := s.languages[id]
	if !ok || before == language || (before != "" && !s.fromOrder[id]) {
		return "", false, nil
	}
	s.languages[id] = language
	return before, true, nil
}

func TestSetCustomerLanguages_setsEachAndRecordsTheChange(t *testing.T) {
	langs := &stubLanguages{languages: map[string]string{"c-1": "", "c-2": "en", "c-3": "nl"}}
	outbox := &eventrecordtest.Outbox{}

	changed, err := appcustomers.NewCustomerLanguageUseCase(newMockGormDB(t), langs, outbox).
		Set(context.Background(), []string{"c-2", "c-1", "c-3", "c-1", "missing"}, "nl")

	require.NoError(t, err)
	assert.Equal(t, []string{"c-1", "c-2"}, changed, "c-3 was nl already; an unknown id is skipped")
	assert.Equal(t, map[string]string{"c-1": "nl", "c-2": "nl", "c-3": "nl"}, langs.languages)
	require.Len(t, outbox.Events, 2)
	for i, before := range []string{"", "en"} {
		e := outbox.Events[i]
		assert.Equal(t, "customers.customer.updated", e.Subject)
		assert.Equal(t, changed[i], e.Payload["entity_id"])
		assert.Equal(t, map[string][2]any{"document_language": {before, "nl"}}, e.Changes())
		assert.Equal(t, map[string]any{"reason": "language_set"}, e.Data())
	}
}

func TestSetCustomerLanguages_clearingGoesBackToTheShopsLanguage(t *testing.T) {
	langs := &stubLanguages{languages: map[string]string{"c-1": "pt-BR"}}

	changed, err := appcustomers.NewCustomerLanguageUseCase(newMockGormDB(t), langs, &eventrecordtest.Outbox{}).
		Set(context.Background(), []string{"c-1"}, "")

	require.NoError(t, err)
	assert.Equal(t, []string{"c-1"}, changed)
	assert.Equal(t, "", langs.languages["c-1"])
}

func TestSetCustomerLanguages_refusesALanguageCommerceOSDoesNotSpeak(t *testing.T) {
	langs := &stubLanguages{languages: map[string]string{"c-1": ""}}

	_, err := appcustomers.NewCustomerLanguageUseCase(nil, langs, &eventrecordtest.Outbox{}).
		Set(context.Background(), []string{"c-1"}, "de")

	assert.ErrorIs(t, err, customersDomain.ErrInvalidDocumentLanguage)
	assert.Equal(t, "", langs.languages["c-1"])
}

func TestSetCustomerLanguages_noCustomersIsNothing(t *testing.T) {
	changed, err := appcustomers.NewCustomerLanguageUseCase(nil, &stubLanguages{}, &eventrecordtest.Outbox{}).
		Set(context.Background(), nil, "nl")

	require.NoError(t, err)
	assert.Empty(t, changed)
}

func TestSetCustomerLanguages_aFailedWriteIsReturned(t *testing.T) {
	boom := errors.New("boom")
	_, err := appcustomers.NewCustomerLanguageUseCase(newMockGormDB(t), &stubLanguages{err: boom}, &eventrecordtest.Outbox{}).
		Set(context.Background(), []string{"c-1"}, "nl")

	assert.ErrorIs(t, err, boom)
}

// An order's language -- what the customer chose in the shop -- becomes
// the customer's, until staff set one by hand (#386).
func TestFillCustomerLanguageFromOrder(t *testing.T) {
	for _, tc := range []struct {
		name, before string
		fromOrder    bool
		order, want  string
		recorded     bool
	}{
		{"no language yet", "", false, "nl", "nl", true},
		{"one from an earlier order", "pt-BR", true, "nl", "nl", true},
		{"staff set one", "en", false, "nl", "en", false},
		{"the order's is the same", "nl", true, "nl", "nl", false},
		{"the order's is unknown", "", false, "", "", false},
		{"the order's is not one CommerceOS speaks", "", false, "de", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			langs := &stubLanguages{languages: map[string]string{"c-1": tc.before}, fromOrder: map[string]bool{"c-1": tc.fromOrder}}
			outbox := &eventrecordtest.Outbox{}
			db := newMockGormDB(t)

			err := appcustomers.NewCustomerLanguageUseCase(db, langs, outbox).FromOrder(context.Background(), "c-1", "order-1", tc.order)

			require.NoError(t, err)
			assert.Equal(t, tc.want, langs.languages["c-1"])
			if !tc.recorded {
				assert.Empty(t, outbox.Events)
				return
			}
			require.Len(t, outbox.Events, 1)
			e := outbox.Events[0]
			assert.Equal(t, "customers.customer.updated", e.Subject)
			assert.Equal(t, map[string][2]any{"document_language": {tc.before, tc.order}}, e.Changes())
			assert.Equal(t, map[string]any{"reason": "language_from_order", "sales_order_id": "order-1"}, e.Data())
		})
	}
}

func TestFillCustomerLanguageFromOrder_aGuestOrderIsNothing(t *testing.T) {
	langs := &stubLanguages{languages: map[string]string{}}

	err := appcustomers.NewCustomerLanguageUseCase(nil, langs, &eventrecordtest.Outbox{}).FromOrder(context.Background(), "", "order-1", "nl")

	require.NoError(t, err)
	assert.Empty(t, langs.languages)
}

// Staff chose a language for a message and asked to remember it: it
// replaces the customer's, as staff setting it does.
func TestRememberCustomerLanguageFromMessage(t *testing.T) {
	langs := &stubLanguages{languages: map[string]string{"c-1": "en"}}
	outbox := &eventrecordtest.Outbox{}

	require.NoError(t, appcustomers.NewCustomerLanguageUseCase(newMockGormDB(t), langs, outbox).
		RememberFromMessage(context.Background(), "c-1", "so-1", "nl"))

	assert.Equal(t, "nl", langs.languages["c-1"])
	require.Len(t, outbox.Events, 1)
	assert.Equal(t, map[string]any{"reason": "language_from_message", "sales_order_id": "so-1"}, outbox.Events[0].Data())
	assert.Equal(t, [2]any{"en", "nl"}, outbox.Events[0].Changes()["document_language"])

	assert.NoError(t, appcustomers.NewCustomerLanguageUseCase(nil, langs, outbox).RememberFromMessage(context.Background(), "", "so-1", "nl"), "a guest")
	assert.Len(t, outbox.Events, 1)
}
