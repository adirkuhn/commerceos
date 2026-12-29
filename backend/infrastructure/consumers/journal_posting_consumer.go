package consumers

import (
	"context"
	"encoding/json"
	"log"
	"strings"

	"github.com/nats-io/nats.go"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// journalPoster is application/posting.Service (ISP).
type journalPoster interface {
	Sync(ctx context.Context, t posting.SourceType, id string) error
	SyncAll(ctx context.Context, changed bool, types ...posting.SourceType) (int, error)
}

// postingWork is what one event asks of the poster: documents to sync,
// or a sweep of whole kinds.
type postingWork struct {
	docs []postingDoc
	// sweep, when set, syncs every document of these kinds (all kinds when
	// empty and all is true); changed narrows it to the documents changed
	// since they were last looked at.
	sweep   []posting.SourceType
	all     bool
	changed bool
}

type postingDoc struct {
	t  posting.SourceType
	id string
}

type postingRoute func(e events.EntityAction) postingWork

func syncEntity(t posting.SourceType) postingRoute {
	return func(e events.EntityAction) postingWork {
		return postingWork{docs: []postingDoc{{t, e.EntityID}}}
	}
}

// syncPayment syncs the payment, and the bank transaction it was paid
// from when the event names one.
func syncPayment(t posting.SourceType) postingRoute {
	return func(e events.EntityAction) postingWork {
		w := postingWork{docs: []postingDoc{{t, e.EntityID}}}
		if tx, ok := e.Data["bank_transaction_id"].(string); ok && tx != "" {
			w.docs = append(w.docs, postingDoc{posting.BankTransaction, tx})
		}
		return w
	}
}

// syncDataTransaction syncs the transaction the event's data names.
func syncDataTransaction(e events.EntityAction) postingWork {
	if tx, ok := e.Data["transaction_id"].(string); ok && tx != "" {
		return postingWork{docs: []postingDoc{{posting.BankTransaction, tx}}}
	}
	return sweepUnpostedTransactions(e)
}

func sweepUnpostedTransactions(events.EntityAction) postingWork {
	return postingWork{sweep: []posting.SourceType{posting.BankTransaction}, changed: true}
}

func sweepEverything(events.EntityAction) postingWork { return postingWork{all: true} }

// sweepCatchUp syncs the documents changed since they were last looked
// at, or every document when the shop asked for a full catch-up.
func sweepCatchUp(e events.EntityAction) postingWork {
	full, _ := e.Data["full"].(bool)
	return postingWork{all: true, changed: !full}
}

// sweepAssets posts every fixed asset entry again: an asset's change
// can move any of its months.
func sweepAssets(events.EntityAction) postingWork {
	return postingWork{sweep: []posting.SourceType{posting.FixedAsset, posting.AssetDepreciation, posting.AssetDisposal}}
}

// syncReposted syncs the incoming documents the event lists to post again.
func syncReposted(e events.EntityAction) postingWork {
	var w postingWork
	ids, _ := e.Data["repost_document_ids"].([]any)
	for _, id := range ids {
		if s, ok := id.(string); ok {
			w.docs = append(w.docs, postingDoc{posting.IncomingDocument, s})
		}
	}
	return w
}

// syncMergedParty posts again the documents whose entries named a
// customer or supplier merged away (data.repost, each type:id), so they
// name the one kept; every document when there were too many to list.
// An incoming document's merge lists its documents the same way.
func syncMergedParty(e events.EntityAction) postingWork {
	if all, _ := e.Data["repost_all"].(bool); all {
		return postingWork{all: true}
	}
	var w postingWork
	docs, _ := e.Data["repost"].([]any)
	for _, d := range docs {
		s, _ := d.(string)
		if t, id, ok := strings.Cut(s, ":"); ok && t != "" && id != "" {
			w.docs = append(w.docs, postingDoc{posting.SourceType(t), id})
		}
	}
	return w
}

// sweepStockDays posts the days whose stock moved since they were posted.
func sweepStockDays(events.EntityAction) postingWork {
	return postingWork{sweep: []posting.SourceType{posting.StockDay}, changed: true}
}

// JournalPostingRoutes are the events that post documents to the journal.
var JournalPostingRoutes = map[string]postingRoute{
	events.InvoiceIssued.Subject:                syncEntity(posting.SalesInvoice),
	events.InvoiceDeleted.Subject:               syncEntity(posting.SalesInvoice),
	events.InvoiceExternalRecorded.Subject:      syncEntity(posting.SalesInvoice),
	events.InvoiceExternalUpdated.Subject:       syncEntity(posting.SalesInvoice),
	events.InvoiceExternalDeleted.Subject:       syncEntity(posting.SalesInvoice),
	events.InvoicePaymentRecorded.Subject:       syncPayment(posting.InvoicePayment),
	events.InvoicePaymentDeleted.Subject:        syncPayment(posting.InvoicePayment),
	events.InvoicePaymentBooked.Subject:         syncPayment(posting.InvoicePayment),
	events.InvoicePaymentAccountChanged.Subject: syncPayment(posting.InvoicePayment),
	events.IncomingDocumentBooked.Subject:       syncEntity(posting.IncomingDocument),
	events.IncomingDocumentReopened.Subject:     syncEntity(posting.IncomingDocument),
	events.IncomingDocumentDeleted.Subject:      syncEntity(posting.IncomingDocument),
	// Naming a delivery changes what the order's other invoices clear.
	events.IncomingDocumentDeliverySet.Subject:   syncReposted,
	events.AssetCreated.Subject:                  sweepAssets,
	events.AssetUpdated.Subject:                  sweepAssets,
	events.AssetDeleted.Subject:                  sweepAssets,
	events.AssetDisposed.Subject:                 sweepAssets,
	events.AssetRestored.Subject:                 sweepAssets,
	events.AssetAccountsSetUp.Subject:            sweepAssets,
	events.IncomingPaymentRecorded.Subject:       syncPayment(posting.IncomingPayment),
	events.IncomingPaymentDeleted.Subject:        syncPayment(posting.IncomingPayment),
	events.IncomingPaymentBooked.Subject:         syncPayment(posting.IncomingPayment),
	events.IncomingDocumentRecategorised.Subject: syncEntity(posting.IncomingDocument),
	events.BankTransactionCreated.Subject:        syncEntity(posting.BankTransaction),
	events.BankTransactionUpdated.Subject:        syncEntity(posting.BankTransaction),
	events.BankTransactionDeleted.Subject:        syncEntity(posting.BankTransaction),
	events.BankTransactionMerged.Subject:         syncEntity(posting.BankTransaction),
	events.BankTransactionMatched.Subject:        syncEntity(posting.BankTransaction),
	events.BankTransactionUnmatched.Subject:      syncEntity(posting.BankTransaction),
	events.BankPaymentBatchMatched.Subject:       syncDataTransaction,
	events.BankStatementImported.Subject:         sweepUnpostedTransactions,
	events.BankImportDeleted.Subject:             sweepUnpostedTransactions,
	events.BankConnectionSynced.Subject:          sweepUnpostedTransactions,
	events.ChartSetUp.Subject:                    sweepEverything,
	events.ChartConfirmed.Subject:                sweepEverything,
	events.BooksStartChanged.Subject:             sweepEverything,
	events.PostingCatchUpRequested.Subject:       sweepCatchUp,
	// A merged party's entries are posted again naming the one kept.
	events.CustomerMerged.Subject: syncMergedParty,
	events.SupplierMerged.Subject: syncMergedParty,
	// A merged document's entry is reversed, the kept one's and those of
	// the payments moved onto it (and their bank transactions) posted again.
	events.IncomingDocumentMerged.Subject: syncMergedParty,
	// So is a merged sales invoice's: its payments moved onto the kept one.
	events.InvoiceMerged.Subject: syncMergedParty,
	// A corrected invoice posts again; a reissued one's payments moved
	// onto the new invoice (and their bank transactions) post again.
	events.InvoiceCorrected.Subject: syncEntity(posting.SalesInvoice),
	// So does an imported one corrected to its bookkeeping's amounts.
	events.InvoiceImportCorrected.Subject: syncEntity(posting.SalesInvoice),
	events.InvoiceReissued.Subject:        syncMergedParty,
	// A reopened invoice is a draft again: its entry is reversed now, not
	// at the nightly catch-up, and posted anew when it is issued again.
	events.InvoiceReopened.Subject: syncEntity(posting.SalesInvoice),
	// A stock movement carries no day, so the days moved since their entry
	// post again; cost frozen on a sale later is caught by the daily run.
	events.InventoryStockChanged{}.EventName(): sweepStockDays,
}

// JournalPostingConsumerName is the durable name for one subject.
func JournalPostingConsumerName(subject string) string {
	return "journal-posting-" + strings.ReplaceAll(subject, ".", "-")
}

// JournalPostingConsumer posts the documents an event touched to the
// journal. One instance per subject. Idempotent via
// ProcessedEventRepository, and posting itself never posts a document
// twice. A document that cannot be posted is kept as a posting problem by
// the poster and the event nacked, so it is retried and then
// dead-lettered.
type JournalPostingConsumer struct {
	name      string
	processed events.ProcessedEventRepository
	dlq       dlqPublisher
	route     postingRoute
	poster    journalPoster
}

func NewJournalPostingConsumer(subject string, processed events.ProcessedEventRepository, poster journalPoster, dlq dlqPublisher) *JournalPostingConsumer {
	return &JournalPostingConsumer{name: JournalPostingConsumerName(subject), processed: processed, dlq: dlq,
		route: JournalPostingRoutes[subject], poster: poster}
}

func (c *JournalPostingConsumer) Name() string { return c.name }

func (c *JournalPostingConsumer) Handle(msg *nats.Msg) {
	var e events.EntityAction
	if err := json.Unmarshal(msg.Data, &e); err != nil || e.TenantID == "" || c.route == nil {
		log.Printf("%s: invalid payload, dropping (not retryable): %v", c.name, err)
		ackOrLog(msg, c.name)
		return
	}
	ctx := tenant.WithTenantID(context.Background(), e.TenantID)
	done, err := c.processed.IsProcessed(ctx, e.EventID, c.name)
	if err != nil {
		nakOrDeadLetter(c.dlq, msg, c.name+": check processed "+e.EventID, err)
		return
	}
	if done {
		ackOrLog(msg, c.name)
		return
	}
	if err := c.run(ctx, c.route(e)); err != nil {
		nakOrDeadLetter(c.dlq, msg, c.name+": post "+e.EntityID, err)
		return
	}
	if err := c.processed.MarkProcessed(ctx, e.EventID, c.name); err != nil {
		// safe to retry: what is posted stays posted
		nakOrDeadLetter(c.dlq, msg, c.name+": mark processed "+e.EventID, err)
		return
	}
	ackOrLog(msg, c.name)
}

func (c *JournalPostingConsumer) run(ctx context.Context, w postingWork) error {
	for _, d := range w.docs {
		if d.id == "" {
			continue
		}
		if err := c.poster.Sync(ctx, d.t, d.id); err != nil {
			return err
		}
	}
	if w.all || len(w.sweep) > 0 {
		if n, err := c.poster.SyncAll(ctx, w.changed, w.sweep...); err != nil {
			return err
		} else if n > 0 {
			log.Printf("%s: %d documents could not be posted; see the shop's posting problems", c.name, n)
		}
	}
	return nil
}
