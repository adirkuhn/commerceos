// Package scheduler holds the small cross-tenant "global job" concept --
// recurring work that touches every tenant in one pass (cost-price
// recalculation, expired sale-price/batch sweeps), as opposed to
// domain/channels.SyncSchedule which is one row per tenant connection. See
// migration 085_scheduled_jobs.sql's doc comment for why this has no
// tenant_id/RLS.
package scheduler

import (
	"context"
	"github.com/adirkuhn/commerceos/domain/errs"
	"time"
)

var ErrJobNotFound = errs.New("SCHEDULED_JOB_NOT_FOUND", "scheduled job not found")
var ErrInvalidIntervalMinutes = errs.New("SCHEDULED_JOB_INVALID_INTERVAL", "interval_minutes must be at least 1")

// Known job keys -- application/scheduler's use cases are keyed by these,
// and cmd/scheduler dispatches to them the same way dispatch.go's runners
// map dispatches SyncSchedule rows.
const (
	JobExpiredSalePrices           = "expired_sale_prices"
	JobExpiredBatches              = "expired_batches"
	JobCostPriceRecalculation      = "cost_price_recalculation"
	JobResyncAllProductsToChannels = "resync_all_products_to_channels"
	JobPromotionActivation         = "promotion_activation"
	JobReconcileFulfilledOrders    = "reconcile_fulfilled_orders"
	// JobCheckBolShipmentConfirmations asks Bol for the result of every
	// pending shipment confirmation (see application/channels.CheckBolShipmentConfirmationsUseCase).
	JobCheckBolShipmentConfirmations = "check_bol_shipment_confirmations"
	// JobStockExpiryReport is the daily stock-close-to-expiry report for
	// every tenant that turned it on (see application/scheduler.RunStockExpiryReportUseCase).
	JobStockExpiryReport = "stock_expiry_report"
	// JobRepushWooOrderStatuses re-pushes order statuses Woo missed, e.g.
	// during a store outage (see application/channels.RepushWooOrderStatusesUseCase).
	JobRepushWooOrderStatuses = "repush_woo_order_statuses"
	// JobCheckDeadLetters alerts each tenant that has events a consumer
	// gave up on (see application/deadletters.CheckDeadLettersUseCase).
	JobCheckDeadLetters = "check_dead_letters"
	// JobRecurringInvoices makes what every shop's recurring invoices owe
	// today (see application/scheduler.RunRecurringInvoicesUseCase).
	JobRecurringInvoices = "recurring_invoices"
	// JobInvoiceReminders sends the payment reminders every shop's late
	// invoices are due today (see application/scheduler.RunInvoiceRemindersUseCase).
	JobInvoiceReminders = "invoice_reminders"
	// JobInvoiceScheduledSends emails the invoices planned to go out by
	// now (see application/scheduler.RunInvoiceScheduledSendsUseCase).
	JobInvoiceScheduledSends = "invoice_scheduled_sends"
	// JobDocumentScheduledSends emails the quotes (and order
	// confirmations) planned to go out by now (see
	// application/scheduler.RunDocumentScheduledSendsUseCase).
	JobDocumentScheduledSends = "document_scheduled_sends"
	// JobIncomingEmail reads every shop's mailbox for incoming documents
	// (see application/emailin.Poller).
	JobIncomingEmail = "incoming_email"
	// JobBankSync reads every shop's live bank connections once a day and
	// warns of consents ending (see application/banking.Syncer).
	JobBankSync = "bank_sync"
	// JobJournalPosting has every shop with a chart of accounts post what
	// was missed, once a day (see application/posting.Runner).
	JobJournalPosting = "journal_posting"
	// JobECBRates takes the ECB reference rates for every shop that
	// switched them on (see application/fx.ECBRunner).
	JobECBRates = "ecb_rates"
	// JobRecheckBolForSale asks Bol, a few minutes after an offer was
	// created or linked, whether it is for sale -- Bol's answer right
	// after the create is not reliable (see
	// application/channels.RecheckBolForSaleUseCase).
	JobRecheckBolForSale = "recheck_bol_for_sale"
	// JobPurgeSentMessages deletes, once a day, the saved messages older
	// than each shop keeps them (see application/messagecenter.PurgeSentEmailsUseCase).
	JobPurgeSentMessages = "purge_sent_messages"
	// JobRefundDispatch pays pending refunds back through their sales
	// channel or payment provider, one at a time, and checks unclear ones
	// again (see application/oms.RefundDispatcher).
	JobRefundDispatch = "refund_dispatch"
	// JobPayoutReportSync fetches the payout reports of provider accounts
	// linked to a connection (#329; see application/banking.PayoutSyncer).
	JobPayoutReportSync = "payout_report_sync"
)

// JobKeys lists every known job -- cmd/scheduler must have a runner for
// each and a migration must seed each (both guarded by tests).
func JobKeys() []string {
	return []string{
		JobExpiredSalePrices, JobExpiredBatches, JobCostPriceRecalculation, JobResyncAllProductsToChannels,
		JobPromotionActivation, JobReconcileFulfilledOrders, JobCheckBolShipmentConfirmations,
		JobStockExpiryReport, JobRepushWooOrderStatuses, JobCheckDeadLetters, JobRecurringInvoices, JobInvoiceReminders,
		JobInvoiceScheduledSends, JobDocumentScheduledSends, JobIncomingEmail, JobBankSync, JobJournalPosting,
		JobECBRates, JobRecheckBolForSale, JobPurgeSentMessages, JobRefundDispatch, JobPayoutReportSync,
	}
}

type Job struct {
	ID              int64
	JobKey          string
	Enabled         bool
	IntervalMinutes int
	LastRunAt       *time.Time
	LastRunStatus   string // "" | "success" | "error"
	LastRunError    string
	NextRunAt       time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type JobRepository interface {
	ListAll(ctx context.Context) ([]Job, error)
	// ClaimDue takes the enabled jobs due at now for running: each one's
	// NextRunAt moves an interval ahead in the same statement, so a
	// second scheduler polling at the same moment does not get it too.
	// RecordRunResult then sets the real next run.
	ClaimDue(ctx context.Context, now time.Time) ([]Job, error)
	FindByKey(ctx context.Context, jobKey string) (*Job, error)
	// RecordRunResult stamps the outcome of a run that actually happened
	// (ranAt becomes LastRunAt) and schedules the next one.
	RecordRunResult(ctx context.Context, jobKey string, ranAt time.Time, status, errMsg string, nextRunAt time.Time) error
	// TriggerNow pulls NextRunAt to now, without touching LastRun* -- the
	// job hasn't run yet, this just makes cmd/scheduler's next poll tick
	// pick it up (or, for a job whose "run now" instead runs synchronously
	// in the API process, still keeps the persisted schedule consistent so
	// the periodic poll doesn't immediately re-run it again seconds later
	// -- see application/scheduler.RunJobNowUseCase).
	TriggerNow(ctx context.Context, jobKey string) error
	// UpdateConfig sets Enabled/IntervalMinutes -- the super_admin
	// "Scheduled Jobs" page's edit action. Does not touch NextRunAt:
	// enabling a job that was previously disabled picks it up on the next
	// poll tick using whatever NextRunAt already holds (normally already
	// due, since disabling never advances it), and changing the interval
	// only affects the schedule computed after the next run finishes --
	// consistent with how every other config change here behaves, and
	// avoids a wide gap of inactivity if this were called right after a
	// run had just pushed NextRunAt far into the future under the old
	// interval.
	UpdateConfig(ctx context.Context, jobKey string, enabled bool, intervalMinutes int) error
}
