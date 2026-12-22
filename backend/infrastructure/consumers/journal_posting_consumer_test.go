package consumers_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/infrastructure/consumers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubJournalPoster struct {
	synced  []string
	sweeps  []string
	tenants []string
	err     error
}

func (s *stubJournalPoster) Sync(ctx context.Context, t posting.SourceType, id string) error {
	s.synced = append(s.synced, string(t)+":"+id)
	s.tenants = append(s.tenants, tenant.IDFromContext(ctx))
	return s.err
}

func (s *stubJournalPoster) SyncAll(_ context.Context, changed bool, types ...posting.SourceType) (int, error) {
	k := "all"
	if len(types) > 0 {
		k = string(types[0])
	}
	if changed {
		k += ":changed"
	}
	s.sweeps = append(s.sweeps, k)
	return 0, s.err
}

func actionMsg(t *testing.T, subject, eventID, entityID string, data map[string]any) *nats.Msg {
	t.Helper()
	payload, err := json.Marshal(events.EntityAction{Base: events.Base{EventID: eventID, OccurredAt: time.Now()}, TenantID: "tenant-1",
		EntityID: entityID, Data: data})
	require.NoError(t, err)
	return &nats.Msg{Subject: subject, Data: payload}
}

func TestJournalPostingConsumer_postsWhatEachEventTouched(t *testing.T) {
	cases := []struct {
		subject string
		data    map[string]any
		synced  []string
		sweeps  []string
	}{
		{events.InvoiceIssued.Subject, nil, []string{"sales_invoice:x"}, nil},
		{events.InvoiceReopened.Subject, nil, []string{"sales_invoice:x"}, nil},
		{events.IncomingDocumentReopened.Subject, nil, []string{"incoming_document:x"}, nil},
		{events.InvoicePaymentDeleted.Subject, map[string]any{"bank_transaction_id": "tx-9"}, []string{"invoice_payment:x", "bank_transaction:tx-9"}, nil},
		{events.IncomingPaymentRecorded.Subject, nil, []string{"incoming_payment:x"}, nil},
		{events.IncomingPaymentBooked.Subject, map[string]any{"bank_transaction_id": "tx-4"}, []string{"incoming_payment:x", "bank_transaction:tx-4"}, nil},
		{events.InvoicePaymentBooked.Subject, nil, []string{"invoice_payment:x"}, nil},
		{events.IncomingDocumentRecategorised.Subject, nil, []string{"incoming_document:x"}, nil},
		{events.BankTransactionMatched.Subject, nil, []string{"bank_transaction:x"}, nil},
		{events.BankPaymentBatchMatched.Subject, map[string]any{"transaction_id": "tx-3"}, []string{"bank_transaction:tx-3"}, nil},
		{events.BankStatementImported.Subject, nil, nil, []string{"bank_transaction:changed"}},
		{events.ChartSetUp.Subject, nil, nil, []string{"all"}},
		{events.ChartConfirmed.Subject, nil, nil, []string{"all"}},
		{events.IncomingDocumentDeliverySet.Subject, map[string]any{"repost_document_ids": []any{"doc-1", "doc-2"}},
			[]string{"incoming_document:doc-1", "incoming_document:doc-2"}, nil},
		{events.IncomingDocumentDeliverySet.Subject, map[string]any{"delivery_id": "d-1"}, nil, nil},
		{events.PostingCatchUpRequested.Subject, map[string]any{"full": false}, nil, []string{"all:changed"}},
		{events.PostingCatchUpRequested.Subject, map[string]any{"full": true}, nil, []string{"all"}},
		{events.CustomerMerged.Subject, map[string]any{"merged_id": "c-2", "repost": []any{"sales_invoice:i-1", "bank_transaction:t-1", "junk"}},
			[]string{"sales_invoice:i-1", "bank_transaction:t-1"}, nil},
		{events.SupplierMerged.Subject, map[string]any{"merged_id": "s-2", "repost_all": true}, nil, []string{"all"}},
		{events.SupplierMerged.Subject, map[string]any{"merged_id": "s-2"}, nil, nil},
		{events.IncomingDocumentMerged.Subject, map[string]any{"merged_id": "d-2", "repost": []any{"incoming_document:d-2",
			"incoming_document:d-1", "incoming_payment:p-1", "bank_transaction:t-1"}},
			[]string{"incoming_document:d-2", "incoming_document:d-1", "incoming_payment:p-1", "bank_transaction:t-1"}, nil},
		{events.InvoiceMerged.Subject, map[string]any{"merged_id": "i-2", "repost": []any{"sales_invoice:i-2",
			"sales_invoice:i-1", "invoice_payment:p-1", "bank_transaction:t-1"}},
			[]string{"sales_invoice:i-2", "sales_invoice:i-1", "invoice_payment:p-1", "bank_transaction:t-1"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.subject, func(t *testing.T) {
			processed := &stubProcessedEvents{processed: map[string]bool{}}
			poster := &stubJournalPoster{}
			c := consumers.NewJournalPostingConsumer(tc.subject, processed, poster, &stubDLQPublisher{})

			c.Handle(actionMsg(t, tc.subject, "evt-1", "x", tc.data))

			assert.Equal(t, tc.synced, poster.synced)
			assert.Equal(t, tc.sweeps, poster.sweeps)
			assert.Equal(t, []string{"evt-1|" + consumers.JournalPostingConsumerName(tc.subject)}, processed.marked)
		})
	}
}

func TestJournalPostingConsumer_everyRouteHasItsEvent(t *testing.T) {
	for subject := range consumers.JournalPostingRoutes {
		assert.NotEmpty(t, subject)
	}
	assert.Equal(t, "journal-posting-invoices-invoice-issued", consumers.JournalPostingConsumerName(events.InvoiceIssued.Subject))
}

func TestJournalPostingConsumer_failureIsRetried(t *testing.T) {
	processed := &stubProcessedEvents{processed: map[string]bool{}}
	poster := &stubJournalPoster{err: errors.New("POSTING_FOREIGN_CURRENCY")}
	c := consumers.NewJournalPostingConsumer(events.InvoiceIssued.Subject, processed, poster, &stubDLQPublisher{})

	c.Handle(actionMsg(t, events.InvoiceIssued.Subject, "evt-1", "x", nil))

	assert.Empty(t, processed.marked, "nacked: retried, then dead-lettered")
	assert.Equal(t, []string{"tenant-1"}, poster.tenants)
}

func TestJournalPostingConsumer_dropsABadPayload(t *testing.T) {
	poster := &stubJournalPoster{}
	c := consumers.NewJournalPostingConsumer(events.InvoiceIssued.Subject, &stubProcessedEvents{processed: map[string]bool{}}, poster, &stubDLQPublisher{})
	c.Handle(&nats.Msg{Data: []byte("{")})
	assert.Empty(t, poster.synced)
}

func TestJournalPostingConsumer_skipsAnEventAlreadyHandled(t *testing.T) {
	name := consumers.JournalPostingConsumerName(events.InvoiceIssued.Subject)
	processed := &stubProcessedEvents{processed: map[string]bool{"evt-1|" + name: true}}
	poster := &stubJournalPoster{}
	c := consumers.NewJournalPostingConsumer(events.InvoiceIssued.Subject, processed, poster, &stubDLQPublisher{})
	c.Handle(actionMsg(t, events.InvoiceIssued.Subject, "evt-1", "x", nil))
	assert.Empty(t, poster.synced)
}
