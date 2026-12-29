package events

// Financial accounts and their transactions (backend/application/banking).
// Data never holds an IBAN, a counterparty, a description or a file name:
// ids, kinds, counts and amounts only.
var (
	BankAccountCreated = defineAction("bank.account.created",
		"A financial account was added; entity_id is the account (data: kind, currency).")
	BankAccountUpdated = defineAction("bank.account.updated",
		"A financial account's details were changed; entity_id is the account (data: kind, active).")
	BankAccountDeleted = defineAction("bank.account.deleted",
		"A financial account without transactions was deleted; entity_id is the account (data: kind).")
	BankStatementImported = defineAction("bank.statement.imported",
		"A statement file was read into an account; entity_id is the import (data: account_id, format, added, skipped, adopted).")
	BankImportDeleted = defineAction("bank.import.deleted",
		"An import was undone: its transactions were removed; entity_id is the import (data: account_id, removed).")
	BankTransactionCreated = defineAction("bank.transaction.created",
		"A transaction was typed in by hand; entity_id is the transaction (data: account_id, amount_minor_units, booking_date).")
	BankTransactionUpdated = defineAction("bank.transaction.updated",
		"A transaction typed in by hand was changed; entity_id is the transaction (data: account_id, amount_minor_units, booking_date).")
	BankTransactionDeleted = defineAction("bank.transaction.deleted",
		"A transaction typed in by hand was deleted, or a duplicate row was merged into another (data merged_into); entity_id is the transaction (data: account_id).")
	BankTransactionAdopted = defineAction("bank.transaction.adopted",
		"A statement file or a live connection delivered a transaction the account already had from another source (a bookkeeping import, a hand-typed row, another feed), or a bookkeeping import one the account had from a statement file or a live connection: the stored row took the source's key (a bookkeeping import: its own link) instead of a second row being added; entity_id is the transaction (data: account_id, source file|api|bookkeeping_import, import_id for file|api).")
	BankTransactionMerged = defineAction("bank.transaction.merged",
		"Two rows that were one transaction stored twice were merged: the other row's payments, allocations, import links and source keys moved onto this one and the other row was deleted (bank.transaction.deleted); entity_id is the transaction kept (data: account_id, merged_id).")
	BankCSVMappingUpdated = defineAction("bank.csv_mapping.updated",
		"How an account's own CSV exports read was set; entity_id is the account (data: format).")
	BankTransactionMatched = defineAction("bank.transaction.matched",
		"(Part of) a transaction was matched with a sales invoice, an incoming document, a category or another account; entity_id is the transaction (data: target, via, amount_minor_units).")
	BankTransactionUnmatched = defineAction("bank.transaction.unmatched",
		"A match of a transaction was undone; entity_id is the transaction (data: target, amount_minor_units).")
	BankPayoutBooked = defineAction("bank.payout.booked",
		"A bank transaction was booked as a payout from a payment provider, split into gross, fee and net; entity_id is the transaction (data: provider_account_id, gross_minor_units, fee_minor_units, net_minor_units, fee_detail estimated|typed|unknown, orders).")
	BankRuleCreated = defineAction("bank.rule.created",
		"A matching rule was added; entity_id is the rule (data: auto).")
	BankRuleUpdated = defineAction("bank.rule.updated",
		"A matching rule was changed; entity_id is the rule (data: auto, active).")
	BankRuleDeleted = defineAction("bank.rule.deleted",
		"A matching rule was deleted; entity_id is the rule.")
	BankPaymentBatchCreated = defineAction("bank.payment_batch.created",
		"A supplier payment batch was made; entity_id is the batch (data: account_id, execution_date, items, total_minor_units, method sepa_file|revolut_draft).")
	BankPaymentBatchExported = defineAction("bank.payment_batch.exported",
		"A payment batch's SEPA file was downloaded; entity_id is the batch (data: items, total_minor_units, first).")
	BankPaymentBatchDeleted = defineAction("bank.payment_batch.deleted",
		"A payment batch with nothing matched was deleted; entity_id is the batch (data: reason revolut_refused when Revolut refused its payment draft).")
	BankPaymentBatchSentToRevolut = defineAction("bank.payment_batch.sent_to_revolut",
		"Revolut made a payment draft of a batch, to approve and send in Revolut; entity_id is the batch (data: items, total_minor_units).")
	BankConnectionCreated = defineAction("bank.connection.created",
		"A live bank connection was started; entity_id is the connection (data: provider).")
	BankConnectionAuthorised = defineAction("bank.connection.authorised",
		"A live bank connection was given access (a consent at the bank or an API key); entity_id is the connection (data: provider, accounts linked, offered: accounts waiting for the shop to choose).")
	BankConnectionAccountsChosen = defineAction("bank.connection.accounts_chosen",
		"A shop chose which of the accounts a bank gave access to are read; entity_id is the connection (data: linked, left_out).")
	BankConnectionDeleted = defineAction("bank.connection.deleted",
		"A live bank connection was removed; entity_id is the connection (data: provider; reason abandoned when the hourly job cleared a consent never given or ended).")
	BankConnectionAccountUnlinked = defineAction("bank.connection.account_unlinked",
		"An account is no longer read through a live connection; entity_id is the connection (data: account_id).")
	BankConnectionSynced = defineAction("bank.connection.synced",
		"A live bank connection was read; entity_id is the connection (data: provider, ok, added, skipped, adopted, error_code).")
	BankConnectionSigningKeyChanged = defineAction("bank.connection.signing_key_changed",
		"A Revolut connection's requests are signed with a new key, or no longer signed; entity_id is the connection (data: change set|removed). Never the key.")
	BankConnectionSettingsUpdated = defineAction("bank.connection_settings.updated",
		"A shop's live bank connection settings were changed; entity_id is the tenant (data: enabled, enable_banking, change: settings, key_set, key_removed or revolut_drafts). Never the application id or the key.")
	BankMatchProposalsUpdated = defineAction("bank.match_proposals.updated",
		"Unmatched transactions were looked at for the document each clearly pays, and proposals for the shop to confirm were made or taken away; entity_id is the tenant (data: trigger import|search, checked, added, dropped).")
	BankMatchProposalConfirmed = defineAction("bank.match_proposal.confirmed",
		"The shop confirmed a proposed match: the transaction now pays the document; entity_id is the proposal (data: transaction_id, target invoice|incoming).")
	BankMatchProposalRejected = defineAction("bank.match_proposal.rejected",
		"The shop turned a proposed match down; it is not proposed again; entity_id is the proposal (data: transaction_id, target invoice|incoming).")
	BankPaymentBatchMatched = defineAction("bank.payment_batch.matched",
		"One debit was matched with every open payment of a batch; entity_id is the batch (data: transaction_id, items, amount_minor_units).")
	BankProviderPayoutImported = defineAction("bank.provider_payout.imported",
		"A payment provider's payout was read from its payout report into the provider account, with the movements it settles; entity_id is the payout (data: account_id, import_id, paid_on, lines, charges_minor_units, refunds_minor_units, disputes_minor_units, fees_minor_units, net_minor_units).")
	BankPayoutSyncLinked = defineAction("bank.payout_sync.linked",
		"A payment provider account now reads its payout reports automatically through the shop's connection to the provider (#329); entity_id is the sync (data: account_id, connection_id, sync_from). Never the key.")
	BankPayoutSyncUpdated = defineAction("bank.payout_sync.updated",
		"A provider account's automatic payout reading was changed: another connection or another first day; entity_id is the sync (data: account_id, connection_id, sync_from; changes: connection_id, sync_from).")
	BankPayoutSyncUnlinked = defineAction("bank.payout_sync.unlinked",
		"A provider account no longer reads its payout reports automatically; what was read stays; entity_id is the sync (data: account_id).")
	BankPayoutSyncSynced = defineAction("bank.payout_sync.synced",
		"A provider account's payout report was fetched and read (ok, added, known payouts), or fetching it failed (error_code); entity_id is the sync (data: account_id, ok, added, known, error_code).")
	BankProviderPayoutDeleted = defineAction("bank.provider_payout.deleted",
		"A provider payout was removed with the import that brought it; entity_id is the payout (data: account_id, import_id).")
	BankProviderPayoutBooked = defineAction("bank.provider_payout.booked",
		"A provider payout was booked: its payments linked to the shop's payments booked on the provider account, its fees booked on the payment fees account, a chargeback made a row to match, its net matched to (or adopted from) the bank row that received it, when the payout report is read or when that bank row arrives later (a statement, a feed, a row typed by hand); entity_id is the payout (changes: bank_transaction_id, fee_transaction_id, lines_linked, lines_with_row; data: account_id, adopted).")
)
