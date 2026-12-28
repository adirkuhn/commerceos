import { codedRequest } from '../settings/codedRequest'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'
import type {
  BankAccount, BankAccountInput, BankBalanceCheckResult, BankConnection, BankDuplicatePair, BankSyncResult, BankConnectionSettings, ConnectableBank, ConnectionAvailability, BankImport, BankRule, BankRuleInput, BankTransaction, BankTransactionInput, CsvMapping,
  BatchProblem, ConfirmResult, ProposalPage, ProposalRun, RevolutPayOptions, ImportPreview, LinkInput, Matches, PaidLink, Payee, PaymentBatch, PaymentBatchInput, Payout, PayoutBooking, PayoutBookingInput, Suggestions,
  PaymentDuplicateKind, PaymentDuplicatePair, PaymentSearchFilter, PaymentSearchPage, TransactionFilter, TransactionPage,
  PayoutImportResult, PayoutPage, PayoutSync, ProviderPayoutDetail,
} from './types'

const api = () => appEnv().VITE_API_BASE_URL
const account = (id: string) => `${api()}/bank-accounts/${encodeURIComponent(id)}`
const transaction = (id: string) => `${api()}/bank-transactions/${encodeURIComponent(id)}`

export function listAccounts(token: string): Promise<BankAccount[]> {
  return codedRequest<BankAccount[]>('GET', `${api()}/bank-accounts`, token)
}

export function getAccount(token: string, id: string): Promise<BankAccount> {
  return codedRequest<BankAccount>('GET', account(id), token)
}

export function createAccount(token: string, input: BankAccountInput): Promise<BankAccount> {
  return codedRequest<BankAccount>('POST', `${api()}/bank-accounts`, token, input)
}

export function updateAccount(token: string, id: string, input: BankAccountInput): Promise<BankAccount> {
  return codedRequest<BankAccount>('PUT', account(id), token, input)
}

export function deleteAccount(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', account(id), token)
}

/** A page of transactions with the total, newest first. */
export async function listTransactions(token: string, filter: TransactionFilter): Promise<TransactionPage> {
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(filter)) if (v !== undefined && v !== '') params.set(k, String(v))
  const res = await fetch(`${api()}/bank-transactions?${params}`, { headers: { Authorization: `Bearer ${token}` } })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || envelope?.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return { data: envelope.data, meta: envelope.meta }
}

/** What could pay a sales invoice or incoming document: the likeliest transactions, then a page of those the filters find. */
export async function searchPayments(token: string, filter: PaymentSearchFilter): Promise<PaymentSearchPage> {
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(filter)) if (v !== undefined && v !== '') params.set(k, String(v))
  const res = await fetch(`${api()}/bank-transactions/search?${params}`, { headers: { Authorization: `Bearer ${token}` } })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || envelope?.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return { data: envelope.data, meta: envelope.meta }
}

/** A page of proposed matches waiting for the shop, newest transaction first. */
export async function listProposals(token: string, filter: { account_id?: string; page?: number; per_page?: number }): Promise<ProposalPage> {
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(filter)) if (v !== undefined && v !== '') params.set(k, String(v))
  const res = await fetch(`${api()}/bank-match-proposals?${params}`, { headers: { Authorization: `Bearer ${token}` } })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || envelope?.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return { data: envelope.data, meta: envelope.meta }
}

/** Looks at every unmatched transaction for the document it clearly pays. */
export function searchProposals(token: string): Promise<ProposalRun> {
  return codedRequest<ProposalRun>('POST', `${api()}/bank-match-proposals/search`, token)
}

/** Makes the proposed match, as by hand. */
export function confirmProposal(token: string, id: string): Promise<Matches> {
  return codedRequest<Matches>('POST', `${api()}/bank-match-proposals/${encodeURIComponent(id)}/confirm`, token)
}

export function confirmProposals(token: string, ids: string[]): Promise<ConfirmResult> {
  return codedRequest<ConfirmResult>('POST', `${api()}/bank-match-proposals/confirm`, token, { ids })
}

/** Turns a proposal down; it is not proposed again. */
export function rejectProposal(token: string, id: string): Promise<void> {
  return codedRequest<void>('POST', `${api()}/bank-match-proposals/${encodeURIComponent(id)}/reject`, token)
}

/** Rows of the account that look like one transaction stored twice (from two sources). */
export function listDuplicates(token: string, accountId: string): Promise<BankDuplicatePair[]> {
  return codedRequest<BankDuplicatePair[]>('GET', `${account(accountId)}/duplicates`, token)
}

/** Folds duplicateId into keepId: its matches, import links and bank key move over, and it is deleted. */
export function mergeTransactions(token: string, keepId: string, duplicateId: string): Promise<BankTransaction> {
  return codedRequest<BankTransaction>('POST', `${transaction(keepId)}/merge`, token, { duplicate_id: duplicateId })
}

/** The bank's last reported balance against the account's own; null when no bank reported one. */
export function getBalanceCheck(token: string, accountId: string): Promise<BankBalanceCheckResult> {
  return codedRequest<BankBalanceCheckResult>('GET', `${account(accountId)}/balance-check`, token)
}

export function createTransaction(token: string, accountId: string, input: BankTransactionInput): Promise<BankTransaction> {
  return codedRequest<BankTransaction>('POST', `${account(accountId)}/transactions`, token, input)
}

export function updateTransaction(token: string, id: string, input: BankTransactionInput): Promise<BankTransaction> {
  return codedRequest<BankTransaction>('PUT', transaction(id), token, input)
}

export function deleteTransaction(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', transaction(id), token)
}

export function listImports(token: string, accountId: string): Promise<BankImport[]> {
  return codedRequest<BankImport[]>('GET', `${account(accountId)}/imports`, token)
}

/** Removes an import and the transactions it brought in. */
export function undoImport(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', `${api()}/bank-imports/${encodeURIComponent(id)}`, token)
}

export function getMapping(token: string, accountId: string): Promise<CsvMapping | null> {
  return codedRequest<CsvMapping | null>('GET', `${account(accountId)}/csv-mapping`, token)
}

export function saveMapping(token: string, accountId: string, mapping: CsvMapping): Promise<CsvMapping> {
  return codedRequest<CsvMapping>('PUT', `${account(accountId)}/csv-mapping`, token, mapping)
}

async function formRequest<T>(url: string, token: string, file: File, accountId: string, fields: Record<string, string> = {}): Promise<T> {
  const form = new FormData()
  form.set('file', file)
  if (accountId) form.set('account_id', accountId)
  for (const [k, v] of Object.entries(fields)) form.set(k, v)
  const res = await fetch(url, { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: form })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || envelope?.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return envelope.data as T
}

/** Says what a file is; a CSV to map comes with its first rows. */
export function previewStatement(token: string, file: File, accountId: string): Promise<ImportPreview> {
  return formRequest<ImportPreview>(`${api()}/bank-imports/preview`, token, file, accountId)
}

/**
 * Reads a statement into the account it names, or into accountId. A CSV's
 * column mapping for accountId may come along: it is saved with the import,
 * in one call (#231).
 */
export function importStatement(token: string, file: File, accountId: string, mapping?: CsvMapping): Promise<BankImport[]> {
  return formRequest<BankImport[]>(`${api()}/bank-imports`, token, file, accountId, mapping ? { csv_mapping: JSON.stringify(mapping) } : {})
}

/** Reads a payment provider's payout report into its account, booking what it can. */
export function importPayouts(token: string, file: File, accountId: string): Promise<PayoutImportResult> {
  return formRequest<PayoutImportResult>(`${account(accountId)}/payouts`, token, file, '')
}

/** How the provider account reads its payout reports automatically; null when it does not. */
export async function getPayoutSync(token: string, accountId: string): Promise<PayoutSync | null> {
  try {
    return await codedRequest<PayoutSync>('GET', `${account(accountId)}/payout-sync`, token)
  } catch (e) {
    if (e instanceof CodedApiError && e.code === 'PAYOUT_SYNC_NOT_FOUND') return null
    throw e
  }
}

/** Reads the account's payout reports through the connection, from syncFrom (YYYY-MM-DD) on. */
export function setPayoutSync(token: string, accountId: string, connectionId: string, syncFrom: string): Promise<PayoutSync> {
  return codedRequest<PayoutSync>('PUT', `${account(accountId)}/payout-sync`, token, { connection_id: connectionId, sync_from: syncFrom })
}

/** Stops reading the account's payout reports automatically. */
export function deletePayoutSync(token: string, accountId: string): Promise<void> {
  return codedRequest<void>('DELETE', `${account(accountId)}/payout-sync`, token)
}

/** Takes the next step now: asks for a report, or reads the one being made. */
export function runPayoutSync(token: string, accountId: string): Promise<PayoutSync> {
  return codedRequest<PayoutSync>('POST', `${account(accountId)}/payout-sync/run`, token)
}

/** A page of a provider account's payouts, latest first. */
export async function listPayouts(token: string, accountId: string, filter: { page?: number; per_page?: number }): Promise<PayoutPage> {
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(filter)) if (v !== undefined) params.set(k, String(v))
  const res = await fetch(`${account(accountId)}/payouts?${params}`, { headers: { Authorization: `Bearer ${token}` } })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || envelope?.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return { data: envelope.data, meta: envelope.meta }
}

/** A provider payout with the movements it settles. */
export function getProviderPayout(token: string, id: string): Promise<ProviderPayoutDetail> {
  return codedRequest<ProviderPayoutDetail>('GET', `${api()}/bank-payouts/${encodeURIComponent(id)}`, token)
}

export function getTransaction(token: string, id: string): Promise<BankTransaction> {
  return codedRequest<BankTransaction>('GET', transaction(id), token)
}

export function getMatches(token: string, id: string): Promise<Matches> {
  return codedRequest<Matches>('GET', `${transaction(id)}/matches`, token)
}

/** Matches (part of) a transaction; without an amount as much as fits. */
export function linkTransaction(token: string, id: string, input: LinkInput): Promise<Matches> {
  return codedRequest<Matches>('POST', `${transaction(id)}/matches`, token, input)
}

/** Undoes a match with an invoice or document: the payment it made goes. */
export function unlinkPayment(token: string, id: string, paymentId: string): Promise<Matches> {
  return codedRequest<Matches>('DELETE', `${transaction(id)}/matches/payments/${encodeURIComponent(paymentId)}`, token)
}

export function unlinkAllocation(token: string, id: string, allocationId: string): Promise<Matches> {
  return codedRequest<Matches>('DELETE', `${transaction(id)}/matches/allocations/${encodeURIComponent(allocationId)}`, token)
}

export function getSuggestions(token: string, id: string): Promise<Suggestions> {
  return codedRequest<Suggestions>('GET', `${transaction(id)}/suggestions`, token)
}

export function getPayout(token: string, id: string, providerAccountId: string): Promise<Payout> {
  return codedRequest<Payout>('GET', `${transaction(id)}/payout?account_id=${encodeURIComponent(providerAccountId)}`, token)
}

/**
 * Books money in as a payout from a payment provider: the net moves from the
 * provider account and the fee it kept goes on the payment fees account.
 */
export function bookPayout(token: string, id: string, input: PayoutBookingInput): Promise<PayoutBooking> {
  return codedRequest<PayoutBooking>('POST', `${transaction(id)}/payout-booking`, token, input)
}

/** Which bank transaction made each payment; payments typed in are left out. */
export function listPaidLinks(token: string, paymentIds: string[]): Promise<PaidLink[]> {
  if (paymentIds.length === 0) return Promise.resolve([])
  return codedRequest<PaidLink[]>('GET', `${api()}/bank-paid-links?payment_ids=${encodeURIComponent(paymentIds.join(','))}`, token)
}

export function listRules(token: string): Promise<BankRule[]> {
  return codedRequest<BankRule[]>('GET', `${api()}/bank-rules`, token)
}

export function createRule(token: string, input: BankRuleInput): Promise<BankRule> {
  return codedRequest<BankRule>('POST', `${api()}/bank-rules`, token, input)
}

export function updateRule(token: string, id: string, input: BankRuleInput): Promise<BankRule> {
  return codedRequest<BankRule>('PUT', `${api()}/bank-rules/${encodeURIComponent(id)}`, token, input)
}

export function deleteRule(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', `${api()}/bank-rules/${encodeURIComponent(id)}`, token)
}

/** Booked purchase invoices and receipts with money still to pay; ids narrows them down. */
export function listPayables(token: string, ids?: string[]): Promise<Payee[]> {
  const q = ids && ids.length > 0 ? `?ids=${encodeURIComponent(ids.join(','))}` : ''
  return codedRequest<Payee[]>('GET', `${api()}/bank-payables${q}`, token)
}

const batch = (id: string) => `${api()}/payment-batches/${encodeURIComponent(id)}`

export function listBatches(token: string): Promise<PaymentBatch[]> {
  return codedRequest<PaymentBatch[]>('GET', `${api()}/payment-batches`, token)
}

/** Which documents could not be paid in the batch, and why; nothing is saved. */
export async function checkBatch(token: string, input: PaymentBatchInput): Promise<BatchProblem[]> {
  const out = await codedRequest<{ problems: BatchProblem[] }>('POST', `${api()}/payment-batches/check`, token, input)
  return out.problems
}

export function createBatch(token: string, input: PaymentBatchInput): Promise<PaymentBatch> {
  return codedRequest<PaymentBatch>('POST', `${api()}/payment-batches`, token, input)
}

/** Whether batches can be paid through Revolut payment drafts, and from which accounts. */
export function getRevolutPayOptions(token: string): Promise<RevolutPayOptions> {
  return codedRequest<RevolutPayOptions>('GET', `${api()}/payment-batches/revolut-options`, token)
}

/** Puts a Revolut batch in Revolut that is not there yet; a draft made before is found, not made twice. */
export function sendBatchToRevolut(token: string, id: string): Promise<PaymentBatch> {
  return codedRequest<PaymentBatch>('POST', `${batch(id)}/revolut-draft`, token)
}

export function deleteBatch(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', batch(id), token)
}

/** The batch's SEPA file; the first download makes it no longer a draft. */
export async function exportBatch(token: string, id: string): Promise<{ blob: Blob; name: string }> {
  const res = await fetch(`${batch(id)}/export`, { method: 'POST', headers: { Authorization: `Bearer ${token}` } })
  if (!res.ok) {
    const envelope = await res.json().catch(() => null)
    throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  }
  const disposition = res.headers.get('Content-Disposition') ?? ''
  const name = /filename="?([^";]+)"?/.exec(disposition)?.[1] ?? 'payments.xml'
  return { blob: await res.blob(), name }
}

/** Matches one debit with every open payment of a downloaded batch. */
export function matchBatch(token: string, transactionId: string, batchId: string): Promise<Matches> {
  return codedRequest<Matches>('POST', `${transaction(transactionId)}/matches/batch`, token, { batch_id: batchId })
}

const connection = (id: string) => `${api()}/bank-connections/${encodeURIComponent(id)}`

/** The shop's live connections and which ways to connect it has on. */
export function listConnections(token: string): Promise<{ availability: ConnectionAvailability; connections: BankConnection[] }> {
  return codedRequest('GET', `${api()}/bank-connections`, token)
}

export function listConnectableBanks(token: string, country: string): Promise<ConnectableBank[]> {
  return codedRequest<ConnectableBank[]>('GET', `${api()}/bank-connections/banks?country=${encodeURIComponent(country)}`, token)
}

/** Asks the bank for access; resolves to where to send the user. */
export async function startConsent(token: string, country: string, bank: string, connectionId?: string): Promise<string> {
  const out = await codedRequest<{ url: string }>('POST', `${api()}/bank-connections/consents`, token,
    { country, bank, ...(connectionId ? { connection_id: connectionId } : {}) })
  return out.url
}

export function completeConsent(token: string, state: string, code: string): Promise<BankConnection> {
  return codedRequest<BankConnection>('POST', `${api()}/bank-connections/consents/complete`, token, { state, code })
}

export function connectKey(token: string, key: string): Promise<BankConnection> {
  return codedRequest<BankConnection>('POST', `${api()}/bank-connections/keys`, token, { key })
}

export function replaceKey(token: string, id: string, key: string): Promise<BankConnection> {
  return codedRequest<BankConnection>('PUT', `${connection(id)}/key`, token, { key })
}

/**
 * Makes a key pair for signing Revolut requests. Without an id it starts a
 * connection that waits for the API key made with its public key; with one
 * it replaces that connection's signing key.
 */
export function generateSigningKey(token: string, id?: string): Promise<BankConnection> {
  return id
    ? codedRequest<BankConnection>('PUT', `${connection(id)}/signing-key`, token)
    : codedRequest<BankConnection>('POST', `${api()}/bank-connections/signing-keys`, token)
}

/** Sends a Revolut connection's requests unsigned again. */
export function removeSigningKey(token: string, id: string): Promise<BankConnection> {
  return codedRequest<BankConnection>('DELETE', `${connection(id)}/signing-key`, token)
}

export function syncConnection(token: string, id: string): Promise<BankSyncResult> {
  return codedRequest<BankSyncResult>('POST', `${connection(id)}/sync`, token)
}

export function deleteConnection(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', connection(id), token)
}

/** Links the offered accounts named; the others are not read. startAfterExisting starts an account that already holds
 *  transactions the day after its last one. */
export function chooseConnectionAccounts(token: string, id: string, externalIds: string[], startAfterExisting = false): Promise<BankConnection> {
  return codedRequest<BankConnection>('POST', `${connection(id)}/accounts`, token, { external_ids: externalIds, start_after_existing: startAfterExisting })
}

export function unlinkConnectionAccount(token: string, id: string, accountId: string): Promise<void> {
  return codedRequest<void>('DELETE', `${connection(id)}/accounts/${encodeURIComponent(accountId)}`, token)
}

const settingsURL = () => `${api()}/bank-connection-settings`

/** The shop's live bank connection settings (owners and admins). */
export function getConnectionSettings(token: string): Promise<BankConnectionSettings> {
  return codedRequest<BankConnectionSettings>('GET', settingsURL(), token)
}

export function saveConnectionSettings(token: string, input: { enabled: boolean; enable_banking_app_id: string; cleanup_after_days: number }): Promise<BankConnectionSettings> {
  return codedRequest<BankConnectionSettings>('PUT', settingsURL(), token, input)
}

/** Sets the Enable Banking application's private key (PEM); it is never returned. */
export function setEnableBankingKey(token: string, key: string): Promise<BankConnectionSettings> {
  return codedRequest<BankConnectionSettings>('PUT', `${settingsURL()}/key`, token, { key })
}

/** Offers paying suppliers through Revolut payment drafts or not, and from which account by default. */
export function setRevolutDrafts(token: string, offered: boolean, accountId: string): Promise<BankConnectionSettings> {
  return codedRequest<BankConnectionSettings>('PUT', `${settingsURL()}/revolut-drafts`, token, { offered, account_id: accountId })
}

export function removeEnableBankingKey(token: string): Promise<BankConnectionSettings> {
  return codedRequest<BankConnectionSettings>('DELETE', `${settingsURL()}/key`, token)
}

/** Tries the application with Enable Banking; no bank is asked for access. */
export function checkEnableBanking(token: string): Promise<void> {
  return codedRequest<void>('POST', `${settingsURL()}/check`, token)
}

/**
 * The payments recorded twice on overpaid invoices and supplier documents;
 * with only, those on one document.
 */
export function listPaymentDuplicates(token: string, only?: { kind: PaymentDuplicateKind; documentId: string }): Promise<PaymentDuplicatePair[]> {
  const params = only ? `?${new URLSearchParams({ kind: only.kind, document_id: only.documentId })}` : ''
  return codedRequest<PaymentDuplicatePair[]>('GET', `${api()}/bank-payment-duplicates${params}`, token)
}

/** Removes drop, recorded twice, from the document; keep stays. */
export function mergePaymentDuplicates(token: string, kind: PaymentDuplicateKind, documentId: string, keepId: string, dropId: string): Promise<void> {
  return codedRequest<void>('POST', `${api()}/bank-payment-duplicates/merge`, token,
    { kind, document_id: documentId, keep_id: keepId, drop_id: dropId })
}
